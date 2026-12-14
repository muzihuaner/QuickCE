package probe

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/quickce/quickce/internal/model"
)

func (r *Runner) tcpProbe(ctx context.Context, target string, o model.ProbeOptions) model.ProbeResult {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	timeout := resolveTimeout(o)

	host, port, err := parseHostPort(target, o.Port)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if port <= 0 {
		port = defaultHTTPPort
	}

	address := net.JoinHostPort(host, strconv.Itoa(port))
	res.Data["target"] = target
	res.Data["host"] = host
	res.Data["port"] = port

	start := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	connectMS := time.Since(start).Milliseconds()
	res.Data["connect_ms"] = connectMS

	if err != nil {
		res.Error = fmt.Sprintf("TCP 连接失败: %v", err)
		res.Data["reachable"] = false
		return res
	}
	defer conn.Close()

	res.Success = true
	res.Data["reachable"] = true
	res.Data["local_addr"] = conn.LocalAddr().String()
	res.Data["remote_addr"] = conn.RemoteAddr().String()

	// 尝试读取首包（如 banner），短超时
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		tcpConn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		buf := make([]byte, 512)
		if n, readErr := tcpConn.Read(buf); readErr == nil && n > 0 {
			res.Data["banner"] = string(buf[:n])
		}
	}
	return res
}
