// Package agent 实现 QuickCE 分布式探测节点：注册、心跳、长轮询拉取任务、执行并上报结果。
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/quickce/quickce/internal/model"
	"github.com/quickce/quickce/internal/probe"
	"github.com/quickce/quickce/internal/version"
)

// errNotRegistered 表示服务端已不认识本 Agent（如 Server 重启），需要重新注册
var errNotRegistered = errors.New("agent 未在服务端注册")

// Config Agent 配置
type Config struct {
	ServerURL string            `json:"server_url"` // 如 http://127.0.0.1:8080
	Name      string            `json:"name"`
	Labels    map[string]string `json:"labels,omitempty"`
	Heartbeat time.Duration     `json:"heartbeat_ms"`
	Timeout   time.Duration     `json:"http_timeout_ms"`
}

// UnmarshalJSON 允许配置文件以毫秒整数设置 heartbeat_ms / http_timeout_ms
func (c *Config) UnmarshalJSON(data []byte) error {
	type plain struct {
		ServerURL     string            `json:"server_url"`
		Name          string            `json:"name"`
		Labels        map[string]string `json:"labels"`
		HeartbeatMS   int64             `json:"heartbeat_ms"`
		HTTPTimeoutMS int64             `json:"http_timeout_ms"`
	}
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	c.ServerURL = p.ServerURL
	c.Name = p.Name
	c.Labels = p.Labels
	if p.HeartbeatMS > 0 {
		c.Heartbeat = time.Duration(p.HeartbeatMS) * time.Millisecond
	}
	if p.HTTPTimeoutMS > 0 {
		c.Timeout = time.Duration(p.HTTPTimeoutMS) * time.Millisecond
	}
	return nil
}

// DefaultConfig 默认配置
func DefaultConfig() Config {
	return Config{
		ServerURL: "http://127.0.0.1:8080",
		Name:      defaultName(),
		Heartbeat: 15 * time.Second,
		Timeout:   30 * time.Second,
	}
}

func defaultName() string {
	if h, err := os.Hostname(); err == nil {
		return h
	}
	return "quickce-agent"
}

// Agent 探测节点
type Agent struct {
	cfg    Config
	client *http.Client
	runner *probe.Runner
	logger *log.Logger

	agentID string
	cancel  context.CancelFunc
}

// New 创建 Agent
func New(cfg Config, logger *log.Logger) (*Agent, error) {
	if cfg.ServerURL == "" {
		cfg.ServerURL = "http://127.0.0.1:8080"
	}
	if cfg.Name == "" {
		cfg.Name = defaultName()
	}
	if cfg.Heartbeat <= 0 {
		cfg.Heartbeat = 15 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if logger == nil {
		logger = log.New(os.Stdout, "[agent] ", log.LstdFlags)
	}
	return &Agent{
		cfg:    cfg,
		client: &http.Client{Timeout: cfg.Timeout},
		runner: probe.NewRunner(),
		logger: logger,
	}, nil
}

// Run 启动 Agent（阻塞直到 ctx 取消）
func (a *Agent) Run(ctx context.Context) error {
	a.cfg.ServerURL = trimTrailingSlash(a.cfg.ServerURL)
	ctx, a.cancel = context.WithCancel(ctx)

	// 注册
	if err := a.register(ctx); err != nil {
		return fmt.Errorf("注册失败: %w", err)
	}
	a.logger.Printf("注册成功，Agent ID: %s，名称: %s，连接 %s", a.agentID, a.cfg.Name, a.cfg.ServerURL)

	// 心跳
	go a.heartbeatLoop(ctx)

	// 主循环：长轮询拉取任务
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		task, err := a.pullTask(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			// Server 重启导致注册失效时自动重新注册
			if errors.Is(err, errNotRegistered) {
				a.logger.Printf("检测到服务端注册失效，重新注册...")
				if regErr := a.register(ctx); regErr != nil {
					a.logger.Printf("重新注册失败: %v，2 秒后重试", regErr)
				} else {
					a.logger.Printf("重新注册成功，Agent ID: %s", a.agentID)
				}
			} else {
				a.logger.Printf("拉取任务失败: %v，2 秒后重试", err)
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if task == nil {
			continue
		}

		a.executeAndReport(ctx, task)
	}
}

// register 注册到 Server
func (a *Agent) register(ctx context.Context) error {
	body := model.RegisterRequest{
		Name:    a.cfg.Name,
		Version: version.Version,
		Labels:  a.cfg.Labels,
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.ServerURL+"/api/v1/agents/register", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// 已有 ID 时重连复用
	if a.agentID != "" {
		req.Header.Set("X-QuickCE-AgentID", a.agentID)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("服务端返回 %d: %s", resp.StatusCode, string(respBody))
	}
	var reg model.RegisterResponse
	if err := json.NewDecoder(resp.Body).Decode(&reg); err != nil {
		return fmt.Errorf("解析注册响应失败: %w", err)
	}
	if reg.AgentID == "" {
		return fmt.Errorf("服务端未返回 Agent ID")
	}
	a.agentID = reg.AgentID
	return nil
}

// heartbeatLoop 定时心跳
func (a *Agent) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(a.cfg.Heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.ServerURL+"/api/v1/agents/heartbeat", nil)
			if err != nil {
				continue
			}
			a.setHeaders(req)
			resp, err := a.client.Do(req)
			if err != nil {
				a.logger.Printf("心跳失败: %v", err)
				continue
			}
			resp.Body.Close()
		}
	}
}

// pullTask 长轮询拉取任务
func (a *Agent) pullTask(ctx context.Context) (*model.Task, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.ServerURL+"/api/v1/agents/pull?wait=20", nil)
	if err != nil {
		return nil, err
	}
	a.setHeaders(req)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotRegistered
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("服务端返回 %d: %s", resp.StatusCode, string(body))
	}
	var data struct {
		Success bool        `json:"success"`
		Task    *model.Task `json:"task"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("解析任务失败: %w", err)
	}
	return data.Task, nil
}

// executeAndReport 执行任务并上报结果
func (a *Agent) executeAndReport(ctx context.Context, task *model.Task) {
	a.logger.Printf("收到任务 %s: %s %s", task.ID, task.Request.Type, task.Request.Target)

	// ACK
	if err := a.ack(ctx, task.ID); err != nil {
		a.logger.Printf("ACK 失败: %v", err)
	}

	start := time.Now()
	result := a.runner.Run(ctx, task.Request)
	a.logger.Printf("任务 %s 完成: success=%v duration=%dms", task.ID, result.Success, time.Since(start).Milliseconds())

	if err := a.report(ctx, task.ID, result); err != nil {
		a.logger.Printf("上报结果失败: %v", err)
	}
}

// ack 确认任务
func (a *Agent) ack(ctx context.Context, taskID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.cfg.ServerURL+"/api/v1/agents/tasks/"+taskID+"/ack", nil)
	if err != nil {
		return err
	}
	a.setHeaders(req)
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("状态码 %d", resp.StatusCode)
	}
	return nil
}

// report 上报探测结果
func (a *Agent) report(ctx context.Context, taskID string, result model.ProbeResult) error {
	data, _ := json.Marshal(result)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.cfg.ServerURL+"/api/v1/agents/tasks/"+taskID+"/result", bytes.NewReader(data))
	if err != nil {
		return err
	}
	a.setHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("状态码 %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func (a *Agent) setHeaders(req *http.Request) {
	req.Header.Set("X-QuickCE-AgentID", a.agentID)
	req.Header.Set("User-Agent", "QuickCE-Agent/"+version.Version)
}

func trimTrailingSlash(s string) string {
	for len(s) > 1 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
