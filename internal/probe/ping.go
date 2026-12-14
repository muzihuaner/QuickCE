package probe

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"time"

	"github.com/quickce/quickce/internal/model"
)

func (r *Runner) pingProbe(ctx context.Context, target string, o model.ProbeOptions) model.ProbeResult {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	timeout := resolveTimeout(o)
	count := o.Count
	if count <= 0 {
		count = defaultCount
	}
	if count > 20 {
		count = 20
	}

	dst, err := net.ResolveIPAddr("ip4", target)
	if err != nil {
		res.Error = fmt.Sprintf("DNS 解析失败: %v", err)
		return res
	}
	res.Data["target"] = target
	res.Data["resolved_ip"] = dst.IP.String()

	conn, err := newICMPConn()
	if err != nil {
		// 普通用户无原始套接字权限时，回退到系统 ping 命令
		if fallback, ok := r.systemPing(ctx, target, dst.IP.String(), count, timeout); ok {
			return fallback
		}
		res.Error = err.Error()
		return res
	}
	defer conn.Close()

	id := icmpID()
	perPingTimeout := timeout
	if perPingTimeout > 2*time.Second {
		perPingTimeout = 2 * time.Second
	}

	rtts := make([]int64, 0, count)
	sent, received := 0, 0

	for seq := 0; seq < count; seq++ {
		select {
		case <-ctx.Done():
			res.Error = "探测被取消"
			return res
		default:
		}

		payload := make([]byte, 16)
		binary.BigEndian.PutUint64(payload[0:8], uint64(time.Now().UnixNano()))
		msg := buildEchoRequest(id, seq, payload)

		if _, err := conn.WriteTo(msg, dst); err != nil {
			res.Error = fmt.Sprintf("发送 ICMP 请求失败: %v", err)
			return res
		}
		sent++

		// 每个包的等待窗口
		deadline := time.Now().Add(perPingTimeout)
		for {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			conn.SetReadDeadline(deadline)

			buf := make([]byte, 1500)
			n, _, readErr := conn.ReadFrom(buf)
			if readErr != nil {
				if netErr, ok := readErr.(net.Error); ok && netErr.Timeout() {
					break
				}
				break
			}
			if !isEchoReplyTo(buf[:n], id, seq) {
				continue
			}
			// 校验收到的 payload 中的时间戳
			replyPayload := buf[8:n]
			if rtt, ok := rttFromPayload(replyPayload); ok && rtt >= 0 {
				rtts = append(rtts, rtt.Milliseconds())
				received++
			}
			break
		}
	}

	res.Success = received > 0
	res.Data["packets_sent"] = sent
	res.Data["packets_received"] = received
	if sent > 0 {
		res.Data["packet_loss"] = float64(sent-received) / float64(sent)
	}
	res.Data["rtt_ms"] = rtts

	if len(rtts) > 0 {
		var sum int64
		min, max := rtts[0], rtts[0]
		for _, v := range rtts {
			sum += v
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
		}
		res.Data["min_rtt_ms"] = min
		res.Data["max_rtt_ms"] = max
		res.Data["avg_rtt_ms"] = sum / int64(len(rtts))
	} else {
		res.Error = "未收到任何 ICMP 回复"
	}
	return res
}
