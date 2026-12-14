package probe

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"syscall"
	"time"

	"github.com/quickce/quickce/internal/model"
)

type traceHop struct {
	TTL     int    `json:"ttl"`
	IP      string `json:"ip"`
	RTTMS   int64  `json:"rtt_ms"`
	Reached bool   `json:"reached"`
}

func (r *Runner) tracerouteProbe(ctx context.Context, target string, o model.ProbeOptions) model.ProbeResult {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	timeout := resolveTimeout(o)
	maxHops := o.MaxHops
	if maxHops <= 0 {
		maxHops = defaultMaxHops
	}
	if maxHops > 64 {
		maxHops = 64
	}

	dst, err := net.ResolveIPAddr("ip4", target)
	if err != nil {
		res.Error = fmt.Sprintf("DNS 解析失败: %v", err)
		return res
	}
	res.Data["target"] = target
	res.Data["resolved_ip"] = dst.IP.String()

	// 接收 socket（需要 root 权限）
	receiver, err := newICMPConn()
	if err != nil {
		// 普通用户无原始套接字权限时，回退到系统 traceroute 命令
		if fallback, ok := r.systemTraceroute(ctx, target, dst.IP.String(), maxHops, timeout); ok {
			return fallback
		}
		res.Error = err.Error()
		return res
	}
	defer receiver.Close()

	id := icmpID()
	hops := make([]traceHop, 0, maxHops)
	perHopTimeout := timeout / 2
	if perHopTimeout < 300*time.Millisecond {
		perHopTimeout = 300 * time.Millisecond
	}
	if perHopTimeout > 3*time.Second {
		perHopTimeout = 3 * time.Second
	}

	reached := false
	for ttl := 1; ttl <= maxHops; ttl++ {
		select {
		case <-ctx.Done():
			res.Error = "探测被取消"
			return res
		default:
		}

		// 为每一跳建立带 TTL 的发送 socket
		sender, err := newTTLConn(ttl)
		if err != nil {
			res.Error = fmt.Sprintf("设置 TTL 失败: %v", err)
			return res
		}

		payload := make([]byte, 16)
		binary.BigEndian.PutUint64(payload[0:8], uint64(time.Now().UnixNano()))
		msg := buildEchoRequest(id, ttl, payload)
		_, err = sender.WriteTo(msg, dst)
		sender.Close()
		if err != nil {
			res.Error = fmt.Sprintf("发送探测包失败: %v", err)
			return res
		}

		start := time.Now()
		deadline := start.Add(perHopTimeout)
		hop := traceHop{TTL: ttl}
		gotReply := false

		for {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			receiver.SetReadDeadline(deadline)
			buf := make([]byte, 1500)
			n, addr, readErr := receiver.ReadFrom(buf)
			if readErr != nil {
				break
			}
			icmpType := buf[0]
			switch icmpType {
			case icmpTimeExceeded:
				// 内嵌原始 IP 包（20B）+ ICMP 头（8B）
				if n >= 8+20+8 {
					embeddedID := binary.BigEndian.Uint16(buf[8+20+4 : 8+20+6])
					embeddedSeq := binary.BigEndian.Uint16(buf[8+20+6 : 8+20+8])
					if int(embeddedID) == id && int(embeddedSeq) == ttl {
						hop.IP = addr.String()
						hop.RTTMS = time.Since(start).Milliseconds()
						gotReply = true
					}
				}
			case icmpEchoReply:
				if isEchoReplyTo(buf[:n], id, ttl) {
					hop.IP = addr.String()
					hop.RTTMS = time.Since(start).Milliseconds()
					hop.Reached = true
					gotReply = true
					reached = true
				}
			case icmpDestUnreach:
				hop.IP = addr.String()
				hop.RTTMS = time.Since(start).Milliseconds()
				hop.Reached = true
				gotReply = true
				reached = true
			}
			if gotReply {
				break
			}
		}

		if gotReply {
			hops = append(hops, hop)
		} else {
			hops = append(hops, traceHop{TTL: ttl, IP: "*"})
		}
		if reached {
			break
		}
	}

	res.Success = reached
	res.Data["hops"] = hops
	res.Data["max_hops"] = maxHops
	res.Data["reached"] = reached
	if !reached {
		res.Error = fmt.Sprintf("在 %d 跳内未到达目标", maxHops)
	}
	return res
}

// newTTLConn 创建设置了指定 IP_TTL 的 ICMP 连接
func newTTLConn(ttl int) (net.PacketConn, error) {
	lc := net.ListenConfig{
		Control: func(network, address string, rc syscall.RawConn) error {
			var sockErr error
			err := rc.Control(func(fd uintptr) {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL, ttl)
			})
			if err != nil {
				return err
			}
			return sockErr
		},
	}
	return lc.ListenPacket(context.Background(), "ip4:icmp", "0.0.0.0")
}
