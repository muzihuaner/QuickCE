// Package server 实现 QuickCE 中心服务端：RESTful API + Web 界面 + 本地探测 worker。
package server

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/quickce/quickce/internal/model"
	"github.com/quickce/quickce/internal/probe"
)

// Server QuickCE 服务端
type Server struct {
	store      *Store
	runner     *probe.Runner
	config     Config
	httpServer *http.Server

	taskNotify chan struct{}
	workerWg   sync.WaitGroup
	cancel     context.CancelFunc

	localAgentID string
}

// New 创建服务端实例
func New(cfg Config) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		store:        newStore(cfg),
		runner:       probe.NewRunner(),
		config:       cfg,
		taskNotify:   make(chan struct{}, 1),
		cancel:       cancel,
		localAgentID: model.NewID("local"),
	}

	// 仅在启用本地探测时注册内置本地 Agent 并启动 worker
	if cfg.LocalProbe {
		s.store.registerAgent(s.localAgentID, model.RegisterRequest{
			Name:    "本地节点",
			Version: "builtin",
			Labels:  map[string]string{"type": "local", "isp": "本地", "region": "本机"},
		}, "internal")
		s.startLocalWorker(ctx)
	}
	// 定期清理超时任务（分配给离线 agent 的任务重新排队）
	s.startTaskReaper(ctx)

	return s
}

// notifyWorkers 唤醒 worker
func (s *Server) notifyWorkers() {
	select {
	case s.taskNotify <- struct{}{}:
	default:
	}
}

// startLocalWorker 启动本地探测 worker：从任务队列取任务并执行
func (s *Server) startLocalWorker(ctx context.Context) {
	s.workerWg.Add(1)
	go func() {
		defer s.workerWg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.taskNotify:
			case <-time.After(2 * time.Second):
			}

			// 刷新本地节点心跳，避免被超时判定为离线
			s.store.heartbeat(s.localAgentID)

			for {
				task := s.store.assignTask(s.localAgentID)
				if task == nil {
					break
				}
				s.executeLocalTask(ctx, task)
			}
		}
	}()
}

// executeLocalTask 本地执行任务
func (s *Server) executeLocalTask(ctx context.Context, task *model.Task) {
	s.store.markRunning(task.ID, s.localAgentID)
	result := s.runner.Run(ctx, task.Request)
	s.store.completeTask(task.ID, s.localAgentID, result)
}

// startTaskReaper 定期将分配给离线 agent 的旧任务重置为 pending
func (s *Server) startTaskReaper(ctx context.Context) {
	s.workerWg.Add(1)
	go func() {
		defer s.workerWg.Done()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.store.mu.Lock()
				now := time.Now()
				for _, t := range s.store.tasks {
					if t.Status != model.TaskAssigned && t.Status != model.TaskRunning {
						continue
					}
					a, exists := s.store.agents[t.AssignedAgent]
					if !exists || a.Status == model.AgentOffline ||
						now.Sub(a.LastHeartbeat) > s.config.AgentTimeout {
						t.Status = model.TaskPending
						t.AssignedAgent = ""
						t.UpdatedAt = now
					}
				}
				s.store.mu.Unlock()
				s.notifyWorkers()
			}
		}
	}()
}

// Handler 返回 HTTP 路由处理器
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// 系统
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("/", s.handleRoot)

	// 用户 API：任务
	mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	mux.HandleFunc("GET /api/v1/tasks", s.handleListTasks)
	mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	mux.HandleFunc("DELETE /api/v1/tasks/{id}", s.handleDeleteTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/cancel", s.handleCancelTask)

	// 批量拨测 API（多节点）
	mux.HandleFunc("POST /api/v1/batch", s.handleCreateBatch)
	mux.HandleFunc("GET /api/v1/batch", s.handleListBatches)
	mux.HandleFunc("GET /api/v1/batch/{id}", s.handleGetBatch)

	// 用户 API：Agent 与统计
	mux.HandleFunc("GET /api/v1/agents", s.handleListAgents)
	mux.HandleFunc("GET /api/v1/agents/{id}", s.handleGetAgent)
	mux.HandleFunc("GET /api/v1/stats", s.handleStats)

	// 本地网络信息
	mux.HandleFunc("GET /api/v1/localnet", s.handleLocalNet)

	// Agent API
	mux.HandleFunc("POST /api/v1/agents/register", s.handleAgentRegister)
	mux.HandleFunc("POST /api/v1/agents/heartbeat", s.handleAgentHeartbeat)
	mux.HandleFunc("GET /api/v1/agents/pull", s.handleAgentPullTask)
	mux.HandleFunc("POST /api/v1/agents/tasks/{id}/ack", s.handleAgentAck)
	mux.HandleFunc("POST /api/v1/agents/tasks/{id}/result", s.handleAgentResult)

	// CORS 与通用中间件
	return withMiddleware(mux)
}

// withMiddleware 添加 CORS、日志、panic 恢复
func withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-QuickCE-AgentID")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Start 启动 HTTP 服务（阻塞）
func (s *Server) Start() error {
	s.httpServer = &http.Server{
		Addr:              s.config.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Printf("QuickCE Server 启动于 %s\n", s.config.ListenAddr)
	if s.config.EnableTLS {
		return s.httpServer.ListenAndServeTLS(s.config.CertificateFile, s.config.KeyFile)
	}
	return s.httpServer.ListenAndServe()
}

// Shutdown 优雅关闭
func (s *Server) Shutdown(ctx context.Context) error {
	s.cancel()
	if s.httpServer != nil {
		if err := s.httpServer.Shutdown(ctx); err != nil {
			return err
		}
	}
	s.workerWg.Wait()
	return nil
}
