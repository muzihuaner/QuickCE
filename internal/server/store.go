package server

import (
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/quickce/quickce/internal/model"
)

// Store 内存数据存储（线程安全）
type Store struct {
	mu      sync.RWMutex
	tasks   map[string]*model.Task
	agents  map[string]*model.Agent
	batches map[string]*model.Batch
	cfg     Config
}

// Config Server 配置
type Config struct {
	ListenAddr      string        `json:"listen_addr"`
	AgentTimeout    time.Duration `json:"agent_timeout_ms"`
	MaxTasks        int           `json:"max_tasks"`
	LocalProbe      bool          `json:"local_probe"`
	EnableTLS       bool          `json:"enable_tls"`
	CertificateFile string        `json:"certificate_file"`
	KeyFile         string        `json:"key_file"`
}

// UnmarshalJSON 允许配置文件以毫秒整数设置 agent_timeout_ms
func (c *Config) UnmarshalJSON(data []byte) error {
	type plain struct {
		ListenAddr      string `json:"listen_addr"`
		AgentTimeoutMS  int64  `json:"agent_timeout_ms"`
		MaxTasks        int    `json:"max_tasks"`
		LocalProbe      *bool  `json:"local_probe"`
		EnableTLS       bool   `json:"enable_tls"`
		CertificateFile string `json:"certificate_file"`
		KeyFile         string `json:"key_file"`
	}
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	c.ListenAddr = p.ListenAddr
	if p.AgentTimeoutMS > 0 {
		c.AgentTimeout = time.Duration(p.AgentTimeoutMS) * time.Millisecond
	}
	if p.MaxTasks > 0 {
		c.MaxTasks = p.MaxTasks
	}
	if p.LocalProbe != nil {
		c.LocalProbe = *p.LocalProbe
	}
	c.EnableTLS = p.EnableTLS
	c.CertificateFile = p.CertificateFile
	c.KeyFile = p.KeyFile
	return nil
}

// DefaultConfig 默认配置
func DefaultConfig() Config {
	return Config{
		ListenAddr:   ":8080",
		AgentTimeout: 60 * time.Second,
		MaxTasks:     10000,
		LocalProbe:   true,
	}
}

func newStore(cfg Config) *Store {
	return &Store{
		tasks:   make(map[string]*model.Task),
		agents:  make(map[string]*model.Agent),
		batches: make(map[string]*model.Batch),
		cfg:     cfg,
	}
}

// addTask 添加任务
func (s *Store) addTask(task *model.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.MaxTasks > 0 && len(s.tasks) >= s.cfg.MaxTasks {
		return errTaskLimitReached
	}
	s.tasks[task.ID] = task
	return nil
}

// getTask 获取任务
func (s *Store) getTask(id string) (*model.Task, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	return t, ok
}

// listTasks 列出任务（可按状态和类型过滤），按创建时间倒序
func (s *Store) listTasks(status model.TaskStatus, probeType model.ProbeType, limit int) []*model.Task {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		if status != "" && t.Status != status {
			continue
		}
		if probeType != "" && t.Request.Type != probeType {
			continue
		}
		// 返回副本避免外部修改内部状态
		copyTask := *t
		result = append(result, &copyTask)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

// assignTask 为 Agent 分配一个待执行任务
func (s *Store) assignTask(agentID string) *model.Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	// 先将超时 Agent 标记为离线
	for _, a := range s.agents {
		if a.Status == model.AgentOnline && now.Sub(a.LastHeartbeat) > s.cfg.AgentTimeout {
			a.Status = model.AgentOffline
		}
	}

	// 查找待分配或分配给指定 agent 但超时的任务
	var selected *model.Task
	for _, t := range s.tasks {
		if t.Status != model.TaskPending && t.Status != model.TaskAssigned {
			continue
		}
		// 任务指定了 agent，只能由该 agent 执行
		if t.Request.AgentID != "" && t.Request.AgentID != agentID {
			continue
		}
		selected = t
		break
	}
	if selected == nil {
		return nil
	}

	selected.Status = model.TaskAssigned
	selected.AssignedAgent = agentID
	selected.UpdatedAt = now
	copyTask := *selected
	return &copyTask
}

// markRunning 标记任务运行中
func (s *Store) markRunning(taskID, agentID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[taskID]
	if !ok || t.AssignedAgent != agentID {
		return false
	}
	if t.Status != model.TaskAssigned && t.Status != model.TaskPending {
		return false
	}
	t.Status = model.TaskRunning
	t.UpdatedAt = time.Now()
	return true
}

// completeTask 完成任务
func (s *Store) completeTask(taskID, agentID string, result model.ProbeResult) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[taskID]
	if !ok || t.AssignedAgent != agentID {
		return false
	}
	t.Result = &result
	if result.Success {
		t.Status = model.TaskSucceeded
	} else {
		t.Status = model.TaskFailed
		t.Error = result.Error
	}
	t.UpdatedAt = time.Now()

	if a, exists := s.agents[agentID]; exists {
		a.TasksCompleted++
	}

	// 联动更新所属批次状态（已持锁，直接内联判断）
	for _, b := range s.batches {
		for _, tid := range b.TaskIDs {
			if tid != taskID {
				continue
			}
			allDone := true
			for _, id := range b.TaskIDs {
				if bt, ok := s.tasks[id]; ok && !isFinished(bt.Status) {
					allDone = false
					break
				}
			}
			if allDone && b.Status != model.BatchCompleted {
				b.Status = model.BatchCompleted
				b.UpdatedAt = time.Now()
			}
		}
	}
	return true
}

// isFinished 判断任务是否终结
func isFinished(s model.TaskStatus) bool {
	return s == model.TaskSucceeded || s == model.TaskFailed || s == model.TaskCanceled
}

// cancelTask 取消任务
func (s *Store) cancelTask(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return false
	}
	if t.Status == model.TaskSucceeded || t.Status == model.TaskFailed {
		return false
	}
	t.Status = model.TaskCanceled
	t.UpdatedAt = time.Now()
	return true
}

// deleteTask 删除任务
func (s *Store) deleteTask(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.tasks[id]
	if ok {
		delete(s.tasks, id)
	}
	return ok
}

// registerAgent 注册或更新 Agent
func (s *Store) registerAgent(id string, req model.RegisterRequest, addr string) *model.Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()

	a, exists := s.agents[id]
	if !exists {
		a = &model.Agent{
			ID:           id,
			RegisteredAt: now,
		}
		s.agents[id] = a
	}
	a.Name = req.Name
	a.Version = req.Version
	a.Labels = req.Labels
	a.Addr = addr
	a.Status = model.AgentOnline
	a.LastHeartbeat = now
	return a
}

// heartbeat Agent 心跳
func (s *Store) heartbeat(agentID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[agentID]
	if !ok {
		return false
	}
	a.Status = model.AgentOnline
	a.LastHeartbeat = time.Now()
	return true
}

// listAgents 列出 Agent
func (s *Store) listAgents() []*model.Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	result := make([]*model.Agent, 0, len(s.agents))
	for _, a := range s.agents {
		if a.Status == model.AgentOnline && now.Sub(a.LastHeartbeat) > s.cfg.AgentTimeout {
			a.Status = model.AgentOffline
		}
		copyAgent := *a
		result = append(result, &copyAgent)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].RegisteredAt.After(result[j].RegisteredAt)
	})
	return result
}

// getAgent 获取 Agent
func (s *Store) getAgent(id string) (*model.Agent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.agents[id]
	return a, ok
}

// pendingTasks 待处理任务数
func (s *Store) pendingTasks() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, t := range s.tasks {
		if t.Status == model.TaskPending {
			n++
		}
	}
	return n
}

// stats 统计
func (s *Store) stats() model.Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := model.Stats{ByType: make(map[string]int)}
	for _, a := range s.agents {
		st.AgentsTotal++
		if a.Status == model.AgentOnline && time.Since(a.LastHeartbeat) <= s.cfg.AgentTimeout {
			st.AgentsOnline++
		}
	}
	for _, t := range s.tasks {
		st.TasksTotal++
		switch t.Status {
		case model.TaskPending, model.TaskAssigned:
			st.TasksPending++
		case model.TaskRunning:
			st.TasksRunning++
		case model.TaskSucceeded:
			st.TasksSucceeded++
		case model.TaskFailed:
			st.TasksFailed++
		}
		st.ByType[string(t.Request.Type)]++
	}
	return st
}

// selectAgents 根据 batch 请求选择目标节点：优先显式 agent_ids，其次按标签匹配，最后全部在线节点
func (s *Store) selectAgents(req model.BatchRequest) []*model.Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()

	// 全部在线节点（含本地 worker）
	online := make([]*model.Agent, 0, len(s.agents))
	for _, a := range s.agents {
		if a.Status == model.AgentOnline && now.Sub(a.LastHeartbeat) <= s.cfg.AgentTimeout {
			online = append(online, a)
		}
	}

	// 显式指定 agent_ids
	if len(req.AgentIDs) > 0 {
		selected := make([]*model.Agent, 0, len(req.AgentIDs))
		for _, id := range req.AgentIDs {
			for _, a := range online {
				if a.ID == id {
					selected = append(selected, a)
					break
				}
			}
		}
		return selected
	}

	// 按标签筛选
	if len(req.Labels) > 0 {
		selected := make([]*model.Agent, 0)
		for _, a := range online {
			match := true
			for k, v := range req.Labels {
				if a.Labels[k] != v {
					match = false
					break
				}
			}
			if match {
				selected = append(selected, a)
			}
		}
		return selected
	}

	return online
}

// createBatch 创建批量探测：为每个目标节点生成一个独立任务（全部绑定对应 agent）
func (s *Store) createBatch(req model.BatchRequest) (*model.Batch, error) {
	agents := s.selectAgents(req)
	if len(agents) == 0 {
		return nil, errNoOnlineAgent
	}
	if s.cfg.MaxTasks > 0 && len(s.tasks)+len(agents) > s.cfg.MaxTasks {
		return nil, errTaskLimitReached
	}

	now := time.Now()
	batch := &model.Batch{
		ID:        model.NewID("batch"),
		Request:   model.ProbeRequest{Type: req.Type, Target: req.Target, Options: req.Options},
		Status:    model.BatchRunning,
		TaskIDs:   make([]string, 0, len(agents)),
		Tasks:     make([]*model.Task, 0, len(agents)),
		NodeCount: len(agents),
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range agents {
		task := &model.Task{
			ID:        model.NewID("task"),
			Request:   model.ProbeRequest{Type: req.Type, Target: req.Target, Options: req.Options, AgentID: a.ID},
			Status:    model.TaskPending,
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.tasks[task.ID] = task
		batch.TaskIDs = append(batch.TaskIDs, task.ID)
		batch.Tasks = append(batch.Tasks, task)
	}
	s.batches[batch.ID] = batch
	return batch, nil
}

// getBatch 获取批次详情（含各节点任务及结果）
func (s *Store) getBatch(id string) (*model.Batch, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.batches[id]
	if !ok {
		return nil, false
	}
	copyBatch := *b
	copyBatch.Tasks = make([]*model.Task, 0, len(b.TaskIDs))
	for _, tid := range b.TaskIDs {
		if t, exists := s.tasks[tid]; exists {
			taskCopy := *t
			copyBatch.Tasks = append(copyBatch.Tasks, &taskCopy)
		}
	}
	return &copyBatch, true
}

// listBatches 列出批次，按创建时间倒序
func (s *Store) listBatches(limit int) []*model.Batch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*model.Batch, 0, len(s.batches))
	for _, b := range s.batches {
		copyBatch := *b
		copyBatch.Tasks = nil // 列表不返回详细任务
		result = append(result, &copyBatch)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

// updateBatchStatus 根据各任务完成情况刷新批次状态
func (s *Store) updateBatchStatus(batchID string) {
	b, ok := s.batches[batchID]
	if !ok {
		return
	}
	allDone := true
	for _, tid := range b.TaskIDs {
		t, exists := s.tasks[tid]
		if !exists {
			continue
		}
		switch t.Status {
		case model.TaskSucceeded, model.TaskFailed, model.TaskCanceled:
		default:
			allDone = false
		}
	}
	if allDone && b.Status != model.BatchCompleted {
		b.Status = model.BatchCompleted
		b.UpdatedAt = time.Now()
	}
}
