package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/quickce/quickce/internal/model"
	"github.com/quickce/quickce/internal/version"
)

// apiError 统一错误响应
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		json.NewEncoder(w).Encode(v)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]interface{}{
		"error":   message,
		"success": false,
	})
}

// handleHealth 健康检查
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":  "ok",
		"version": version.Version,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

// handleCreateTask 创建探测任务
func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req model.ProbeRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "无效的 JSON 请求: "+err.Error())
		return
	}

	if !req.Type.Valid() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("不支持的探测类型: %s，支持: %v", req.Type, model.ValidProbeTypes))
		return
	}
	if req.Type != model.ProbeIP && strings.TrimSpace(req.Target) == "" {
		writeError(w, http.StatusBadRequest, "target 不能为空")
		return
	}
	if req.AgentID != "" {
		if _, ok := s.store.getAgent(req.AgentID); !ok {
			writeError(w, http.StatusBadRequest, "指定的 Agent 不存在: "+req.AgentID)
			return
		}
	}

	now := time.Now()
	task := &model.Task{
		ID:        model.NewID("task"),
		Request:   req,
		Status:    model.TaskPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.addTask(task); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	// 唤醒 worker 处理待执行任务
	s.notifyWorkers()

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"task":    task,
	})
}

// handleListTasks 列出任务
func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := model.TaskStatus(q.Get("status"))
	probeType := model.ProbeType(q.Get("type"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 100
	}

	tasks := s.store.listTasks(status, probeType, limit)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"total":   len(tasks),
		"tasks":   tasks,
	})
}

// handleGetTask 获取任务详情
func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := s.store.getTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"task":    task,
	})
}

// handleDeleteTask 删除任务
func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.store.deleteTask(id) {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

// handleCancelTask 取消任务
func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.store.cancelTask(id) {
		writeError(w, http.StatusNotFound, "任务不存在或已完成")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

// handleListAgents 列出 Agent
func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	agents := s.store.listAgents()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"total":   len(agents),
		"agents":  agents,
	})
}

// handleGetAgent 获取 Agent 详情
func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	agent, ok := s.store.getAgent(id)
	if !ok {
		writeError(w, http.StatusNotFound, "Agent 不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"agent":   agent,
	})
}

// handleStats 统计信息
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"stats":   s.store.stats(),
	})
}

// handleLocalNet 返回访问者本机公网 IP、IP 版本与归属地信息（本地网络页面使用）。
func (s *Server) handleLocalNet(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	hdrs := proxyHeaderList(r)
	out := map[string]interface{}{
		"success":     true,
		"ip":          ip,
		"ip_version":  ipVersion(ip),
		"remote_addr": r.RemoteAddr,
		"proxy": map[string]interface{}{
			"detected": len(hdrs) > 0,
			"headers":  hdrs,
		},
	}

	// 仅对可路由的公网地址查询归属地，回环/内网地址直接跳过
	if parsed := net.ParseIP(ip); parsed != nil && !parsed.IsLoopback() && !parsed.IsPrivate() && !parsed.IsLinkLocalUnicast() {
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		geo := s.runner.Run(ctx, model.ProbeRequest{
			Type:    model.ProbeIP,
			Target:  ip,
			Options: model.ProbeOptions{Timeout: 4 * time.Second},
		})
		if geo.Success {
			out["geo"] = geo.Data
		} else {
			out["geo_error"] = geo.Error
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// clientIP 提取访问者 IP，优先使用反向代理传递的头部。
func clientIP(r *http.Request) string {
	for _, header := range []string{"X-Forwarded-For", "X-Real-IP"} {
		value := r.Header.Get(header)
		if value == "" {
			continue
		}
		for _, part := range strings.Split(value, ",") {
			if ip := strings.TrimSpace(part); ip != "" {
				return ip
			}
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// ipVersion 返回 "4" 或 "6"，无法解析时返回空字符串。
func ipVersion(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ""
	}
	if parsed.To4() != nil {
		return "4"
	}
	return "6"
}

// proxyHeaderNames 常见的代理/转发请求头，用于识别访问是否经过中转。
var proxyHeaderNames = []string{
	"Forwarded",
	"Via",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"X-Forwarded-Port",
	"X-Real-IP",
	"X-Client-IP",
	"CF-Connecting-IP",
	"True-Client-IP",
	"Proxy-Connection",
	"X-Proxy-User-IP",
}

// proxyHeaderList 返回请求中实际存在的代理/转发头。
func proxyHeaderList(r *http.Request) []map[string]string {
	list := make([]map[string]string, 0)
	for _, name := range proxyHeaderNames {
		value := strings.TrimSpace(r.Header.Get(name))
		if value == "" {
			continue
		}
		if len(value) > 200 {
			value = value[:200] + "..."
		}
		list = append(list, map[string]string{"name": name, "value": value})
	}
	return list
}

// handleAgentRegister Agent 注册
func (s *Server) handleAgentRegister(w http.ResponseWriter, r *http.Request) {
	var req model.RegisterRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "无效的 JSON: "+err.Error())
		return
	}
	if req.Name == "" {
		req.Name = "unnamed-agent"
	}

	// Agent ID 由服务端生成；如果请求里带了 agent_id（重连场景）则复用
	id := r.Header.Get("X-QuickCE-AgentID")
	if id == "" {
		id = model.NewID("agent")
	}

	// 获取远端地址
	addr := r.RemoteAddr
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		addr = forwarded
	}

	s.store.registerAgent(id, req, addr)
	writeJSON(w, http.StatusOK, model.RegisterResponse{
		AgentID:    id,
		ServerTime: time.Now().UTC(),
	})
}

// handleAgentHeartbeat Agent 心跳
func (s *Server) handleAgentHeartbeat(w http.ResponseWriter, r *http.Request) {
	agentID := r.Header.Get("X-QuickCE-AgentID")
	if agentID == "" {
		writeError(w, http.StatusBadRequest, "缺少 X-QuickCE-AgentID 头")
		return
	}
	if !s.store.heartbeat(agentID) {
		writeError(w, http.StatusNotFound, "Agent 未注册")
		return
	}
	writeJSON(w, http.StatusOK, model.HeartbeatResponse{
		ServerTime:   time.Now().UTC(),
		PendingTasks: s.store.pendingTasks(),
	})
}

// handleAgentPullTask Agent 拉取任务（长轮询，最多等待 20 秒）
func (s *Server) handleAgentPullTask(w http.ResponseWriter, r *http.Request) {
	agentID := r.Header.Get("X-QuickCE-AgentID")
	if agentID == "" {
		writeError(w, http.StatusBadRequest, "缺少 X-QuickCE-AgentID 头")
		return
	}
	if !s.store.heartbeat(agentID) {
		writeError(w, http.StatusNotFound, "Agent 未注册")
		return
	}

	wait := 20 * time.Second
	if wq := r.URL.Query().Get("wait"); wq != "" {
		if sec, err := strconv.Atoi(wq); err == nil && sec > 0 && sec <= 60 {
			wait = time.Duration(sec) * time.Second
		}
	}

	deadline := time.Now().Add(wait)
	for {
		task := s.store.assignTask(agentID)
		if task != nil {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"success": true,
				"task":    task,
			})
			return
		}

		remaining := time.Until(deadline)
		if remaining <= 0 || r.Context().Err() != nil {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"success": false,
				"task":    nil,
			})
			return
		}

		select {
		case <-s.taskNotify:
		case <-time.After(minDuration(remaining, 2*time.Second)):
		case <-r.Context().Done():
			return
		}
	}
}

// handleAgentAck Agent 确认开始执行
func (s *Server) handleAgentAck(w http.ResponseWriter, r *http.Request) {
	agentID := r.Header.Get("X-QuickCE-AgentID")
	taskID := r.PathValue("id")
	if !s.store.markRunning(taskID, agentID) {
		writeError(w, http.StatusNotFound, "任务不存在或不属于该 Agent")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

// handleAgentResult Agent 上报结果
func (s *Server) handleAgentResult(w http.ResponseWriter, r *http.Request) {
	agentID := r.Header.Get("X-QuickCE-AgentID")
	taskID := r.PathValue("id")
	if taskID == "" {
		writeError(w, http.StatusBadRequest, "无效的路径")
		return
	}

	var result model.ProbeResult
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&result); err != nil {
		writeError(w, http.StatusBadRequest, "无效的结果 JSON: "+err.Error())
		return
	}
	if result.CompletedAt.IsZero() {
		result.CompletedAt = time.Now().UTC()
	}

	if !s.store.completeTask(taskID, agentID, result) {
		writeError(w, http.StatusNotFound, "任务不存在或不属于该 Agent")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// handleCreateBatch 创建批量探测：一次请求派发到多个节点
func (s *Server) handleCreateBatch(w http.ResponseWriter, r *http.Request) {
	var req model.BatchRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "无效的 JSON 请求: "+err.Error())
		return
	}
	if !req.Type.Valid() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("不支持的探测类型: %s", req.Type))
		return
	}
	if req.Type != model.ProbeIP && strings.TrimSpace(req.Target) == "" {
		writeError(w, http.StatusBadRequest, "target 不能为空")
		return
	}

	batch, err := s.store.createBatch(req)
	if err != nil {
		status := http.StatusServiceUnavailable
		if err == errTaskLimitReached {
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, err.Error())
		return
	}
	s.notifyWorkers()
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"batch":   batch,
	})
}

// handleGetBatch 获取批次详情（含各节点结果）
func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	batch, ok := s.store.getBatch(id)
	if !ok {
		writeError(w, http.StatusNotFound, "批次不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"batch":   batch,
	})
}

// handleListBatches 列出批次历史
func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	_ = limit
	batches := s.store.listBatches(limit)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"total":   len(batches),
		"batches": batches,
	})
}
