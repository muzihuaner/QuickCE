package server

import "errors"

var (
	errTaskLimitReached  = errors.New("任务数量已达上限")
	errNotFound          = errors.New("资源不存在")
	errBadRequest        = errors.New("请求参数错误")
	errAgentNotFound     = errors.New("Agent 不存在")
	errTaskNotAssignable = errors.New("任务不可分配")
	errNoOnlineAgent     = errors.New("没有可用的在线探测节点")
)
