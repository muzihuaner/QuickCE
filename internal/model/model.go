// Package model 定义 QuickCE 的任务、探测请求/结果、Agent 等数据结构。
package model

import (
	"encoding/json"
	"time"
)

// ProbeType 探测类型
type ProbeType string

const (
	ProbeHTTP       ProbeType = "http"
	ProbePing       ProbeType = "ping"
	ProbeTCP        ProbeType = "tcp"
	ProbeDNS        ProbeType = "dns"
	ProbeTraceroute ProbeType = "traceroute"
	ProbeIP         ProbeType = "ip"
)

// ValidProbeTypes 所有支持的探测类型
var ValidProbeTypes = []ProbeType{ProbeHTTP, ProbePing, ProbeTCP, ProbeDNS, ProbeTraceroute, ProbeIP}

func (t ProbeType) Valid() bool {
	for _, v := range ValidProbeTypes {
		if t == v {
			return true
		}
	}
	return false
}

// TaskStatus 任务状态
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskAssigned  TaskStatus = "assigned"
	TaskRunning   TaskStatus = "running"
	TaskSucceeded TaskStatus = "succeeded"
	TaskFailed    TaskStatus = "failed"
	TaskCanceled  TaskStatus = "canceled"
)

// ProbeOptions 探测参数，不同探测类型使用其中不同字段。
type ProbeOptions struct {
	Timeout time.Duration `json:"timeout_ms,omitempty"` // 序列化为毫秒
	Count   int           `json:"count,omitempty"`      // ping 次数
	Port    int           `json:"port,omitempty"`       // TCP 端口
	Method  string        `json:"method,omitempty"`     // HTTP 方法
	DNSType string        `json:"dns_type,omitempty"`   // A/AAAA/MX/CNAME/TXT/NS
	MaxHops int           `json:"max_hops,omitempty"`   // traceroute 最大跳数
}

// MarshalJSON 把 Timeout 以毫秒输出，便于前端展示
func (o ProbeOptions) MarshalJSON() ([]byte, error) {
	type alias struct {
		TimeoutMS int    `json:"timeout_ms,omitempty"`
		Count     int    `json:"count,omitempty"`
		Port      int    `json:"port,omitempty"`
		Method    string `json:"method,omitempty"`
		DNSType   string `json:"dns_type,omitempty"`
		MaxHops   int    `json:"max_hops,omitempty"`
	}
	a := alias{
		TimeoutMS: int(o.Timeout / time.Millisecond),
		Count:     o.Count,
		Port:      o.Port,
		Method:    o.Method,
		DNSType:   o.DNSType,
		MaxHops:   o.MaxHops,
	}
	return json.Marshal(a)
}

// UnmarshalJSON 从毫秒解析 Timeout
func (o *ProbeOptions) UnmarshalJSON(data []byte) error {
	var a struct {
		TimeoutMS int    `json:"timeout_ms"`
		Count     int    `json:"count"`
		Port      int    `json:"port"`
		Method    string `json:"method"`
		DNSType   string `json:"dns_type"`
		MaxHops   int    `json:"max_hops"`
	}
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	o.Timeout = time.Duration(a.TimeoutMS) * time.Millisecond
	o.Count = a.Count
	o.Port = a.Port
	o.Method = a.Method
	o.DNSType = a.DNSType
	o.MaxHops = a.MaxHops
	return nil
}

// ProbeRequest 探测请求（用户提交）
type ProbeRequest struct {
	Type    ProbeType    `json:"type"`
	Target  string       `json:"target"`
	Options ProbeOptions `json:"options,omitempty"`
	AgentID string       `json:"agent_id,omitempty"` // 指定执行 agent，空则自动调度
}

// ProbeResult 探测结果（Agent 上报）
type ProbeResult struct {
	Success     bool                   `json:"success"`
	Error       string                 `json:"error,omitempty"`
	Data        map[string]interface{} `json:"data,omitempty"`
	DurationMS  int64                  `json:"duration_ms"`
	CompletedAt time.Time              `json:"completed_at"`
}

// Task 探测任务
type Task struct {
	ID            string       `json:"id"`
	Request       ProbeRequest `json:"request"`
	Status        TaskStatus   `json:"status"`
	AssignedAgent string       `json:"assigned_agent,omitempty"`
	Result        *ProbeResult `json:"result,omitempty"`
	Error         string       `json:"error,omitempty"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

// AgentStatus Agent 在线状态
type AgentStatus string

const (
	AgentOnline  AgentStatus = "online"
	AgentOffline AgentStatus = "offline"
)

// Agent Agent 节点信息
type Agent struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	Addr           string            `json:"addr"`
	Labels         map[string]string `json:"labels,omitempty"`
	Status         AgentStatus       `json:"status"`
	LastHeartbeat  time.Time         `json:"last_heartbeat"`
	RegisteredAt   time.Time         `json:"registered_at"`
	TasksCompleted int64             `json:"tasks_completed"`
}

// RegisterRequest Agent 注册请求
type RegisterRequest struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Labels  map[string]string `json:"labels,omitempty"`
}

// RegisterResponse Agent 注册响应
type RegisterResponse struct {
	AgentID    string    `json:"agent_id"`
	ServerTime time.Time `json:"server_time"`
}

// HeartbeatRequest Agent 心跳请求
type HeartbeatRequest struct {
	AgentID string `json:"agent_id"`
}

// HeartbeatResponse Agent 心跳响应
type HeartbeatResponse struct {
	ServerTime   time.Time `json:"server_time"`
	PendingTasks int       `json:"pending_tasks"`
}

// BatchStatus 批量探测状态
type BatchStatus string

const (
	BatchRunning   BatchStatus = "running"
	BatchCompleted BatchStatus = "completed"
)

// BatchRequest 批量探测请求：一次请求派发到多个节点
type BatchRequest struct {
	Type     ProbeType         `json:"type"`
	Target   string            `json:"target"`
	Options  ProbeOptions      `json:"options,omitempty"`
	AgentIDs []string          `json:"agent_ids,omitempty"` // 指定节点，为空则全部在线节点
	Labels   map[string]string `json:"labels,omitempty"`    // 按标签筛选节点，如 {"isp":"电信"}
}

// Batch 批量探测：一个批次包含多个节点的独立任务
type Batch struct {
	ID        string       `json:"id"`
	Request   ProbeRequest `json:"request"`
	Status    BatchStatus  `json:"status"`
	TaskIDs   []string     `json:"task_ids"`
	Tasks     []*Task      `json:"tasks,omitempty"` // 各节点任务及结果
	NodeCount int          `json:"node_count"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// Stats 服务统计
type Stats struct {
	AgentsTotal    int            `json:"agents_total"`
	AgentsOnline   int            `json:"agents_online"`
	TasksTotal     int            `json:"tasks_total"`
	TasksPending   int            `json:"tasks_pending"`
	TasksRunning   int            `json:"tasks_running"`
	TasksSucceeded int            `json:"tasks_succeeded"`
	TasksFailed    int            `json:"tasks_failed"`
	ByType         map[string]int `json:"by_type"`
}

// NewID 生成短 ID（时间戳 + 随机数）
func NewID(prefix string) string {
	return prefix + "_" + time.Now().Format("20060102150405") + "_" + randomHex(6)
}
