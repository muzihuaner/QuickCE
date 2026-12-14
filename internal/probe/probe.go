// Package probe 实现六种网络探测类型：HTTP、Ping、TCP、DNS、Traceroute、IP 查询。
package probe

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/quickce/quickce/internal/model"
)

const (
	defaultTimeout   = 3 * time.Second
	defaultCount     = 4
	defaultMaxHops   = 30
	defaultHTTPPort  = 80
	maxResponseBytes = 64 * 1024 // 结果中最多保留 64KB 的 HTTP body
)

// Runner 探测执行器
type Runner struct {
	// IPQueryEndpoint IP.sb 查询端点，可通过配置覆盖
	IPQueryEndpoint string
}

// NewRunner 创建探测执行器
func NewRunner() *Runner {
	return &Runner{IPQueryEndpoint: "https://api.ip.sb/jsonip"}
}

// Run 根据类型执行探测，永远不 panic，返回结构化结果。
func (r *Runner) Run(ctx context.Context, req model.ProbeRequest) (res model.ProbeResult) {
	started := time.Now()
	res = model.ProbeResult{
		Data:        make(map[string]interface{}),
		CompletedAt: started,
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			res.Success = false
			res.Error = fmt.Sprintf("内部错误: %v", recovered)
		}
		res.DurationMS = time.Since(started).Milliseconds()
		res.CompletedAt = time.Now()
	}()

	target := strings.TrimSpace(req.Target)
	if target == "" && req.Type != model.ProbeIP {
		res.Error = "target 不能为空"
		return
	}

	switch req.Type {
	case model.ProbeHTTP:
		res = r.httpProbe(ctx, target, req.Options)
	case model.ProbePing:
		res = r.pingProbe(ctx, target, req.Options)
	case model.ProbeTCP:
		res = r.tcpProbe(ctx, target, req.Options)
	case model.ProbeDNS:
		res = r.dnsProbe(ctx, target, req.Options)
	case model.ProbeTraceroute:
		res = r.tracerouteProbe(ctx, target, req.Options)
	case model.ProbeIP:
		res = r.ipProbe(ctx, target, req.Options)
	default:
		res.Error = fmt.Sprintf("不支持的探测类型: %s", req.Type)
	}
	return
}

// normalizeTarget 为 HTTP 探测补全 scheme
func normalizeTarget(target string) string {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return target
	}
	return "http://" + target
}

// parseHostPort 解析 host:port，缺省端口由 defaultPort 补齐
func parseHostPort(target string, defaultPort int) (host string, port int, err error) {
	if strings.Contains(target, ":") && !strings.HasPrefix(target, "[") {
		// IPv6 字面量使用 [::1]:port 形式；这里处理 IPv4:port / host:port
		h, p, splitErr := net.SplitHostPort(target)
		if splitErr == nil {
			port, err = strconv.Atoi(p)
			if err != nil || port < 1 || port > 65535 {
				return "", 0, fmt.Errorf("无效端口号: %s", p)
			}
			return h, port, nil
		}
	}
	return target, defaultPort, nil
}

// resolveTimeout 获取超时时间
func resolveTimeout(o model.ProbeOptions) time.Duration {
	if o.Timeout <= 0 {
		return defaultTimeout
	}
	if o.Timeout > 30*time.Second {
		return 30 * time.Second
	}
	return o.Timeout
}
