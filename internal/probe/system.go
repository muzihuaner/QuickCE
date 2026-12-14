package probe

import (
	"context"
	"fmt"
	"math"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/quickce/quickce/internal/model"
)

// 当原始套接字不可用（普通用户无 root / CAP_NET_RAW）时，回退到系统自带的
// ping / traceroute 命令。macOS 的 /usr/sbin/traceroute 带 setuid，ping 也允许
// 普通用户直接使用，因此无需 root 即可完成这两种探测。
var (
	pingRTTRe   = regexp.MustCompile(`time[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)
	pingStatsRe = regexp.MustCompile(`(\d+)\s+packets transmitted,\s+(\d+)\s+(?:packets\s+)?received`)
	pingLossRe  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)%\s+packet loss`)

	traceHopRe = regexp.MustCompile(`^\s*(\d+)\s+(.*)$`)
	traceRTTRe = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*ms`)
)

// systemPing 调用系统 ping 命令执行探测。第二个返回值表示回退是否可用：
// 命令不存在或系统不支持时返回 false，调用方应报告原始套接字错误。
func (r *Runner) systemPing(ctx context.Context, target, ip string, count int, timeout time.Duration) (model.ProbeResult, bool) {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	res.Data["target"] = target
	res.Data["resolved_ip"] = ip

	if runtime.GOOS == "windows" {
		return res, false
	}
	bin, err := exec.LookPath("ping")
	if err != nil {
		return res, false
	}

	perPing := timeout
	if perPing <= 0 || perPing > 2*time.Second {
		perPing = 2 * time.Second
	}
	overall := time.Duration(count)*time.Second + perPing*time.Duration(count) + 2*time.Second
	if overall > 60*time.Second {
		overall = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, overall)
	defer cancel()

	args := []string{"-c", strconv.Itoa(count)}
	if runtime.GOOS == "darwin" {
		args = append(args, "-W", strconv.Itoa(int(perPing/time.Millisecond)))
		args = append(args, "-t", strconv.Itoa(int(math.Ceil(overall.Seconds()))))
	} else {
		waitSec := int(math.Ceil(perPing.Seconds()))
		if waitSec < 1 {
			waitSec = 1
		}
		args = append(args, "-W", strconv.Itoa(waitSec))
		args = append(args, "-w", strconv.Itoa(int(math.Ceil(overall.Seconds()))))
	}
	args = append(args, ip)

	out, runErr := exec.CommandContext(runCtx, bin, args...).CombinedOutput()
	text := string(out)

	sent, received, loss, rtts, sawStats := parseSystemPing(text)
	if !sawStats && len(rtts) == 0 && runErr != nil {
		return res, false
	}
	if !sawStats {
		sent = count
		received = len(rtts)
		if sent > 0 {
			loss = float64(sent-received) / float64(sent)
		}
	}

	res.Data["packets_sent"] = sent
	res.Data["packets_received"] = received
	if sent > 0 {
		res.Data["packet_loss"] = loss
	}
	res.Data["rtt_ms"] = rtts

	if len(rtts) > 0 {
		minV, maxV := rtts[0], rtts[0]
		var sum int64
		for _, v := range rtts {
			sum += v
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		res.Data["min_rtt_ms"] = minV
		res.Data["max_rtt_ms"] = maxV
		res.Data["avg_rtt_ms"] = sum / int64(len(rtts))
	}

	if received > 0 {
		res.Success = true
	} else {
		res.Error = "未收到任何 ICMP 回复"
		if runErr != nil {
			res.Error = "系统 ping 失败: " + summarizeOutput(text, runErr)
		}
	}
	return res, true
}

// parseSystemPing 解析 macOS / Linux ping 的输出。
func parseSystemPing(text string) (sent, received int, loss float64, rtts []int64, sawStats bool) {
	rtts = make([]int64, 0, 4)
	for _, line := range strings.Split(text, "\n") {
		if m := pingRTTRe.FindStringSubmatch(line); m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				rtts = append(rtts, int64(math.Round(v)))
			}
		}
	}
	if m := pingStatsRe.FindStringSubmatch(text); m != nil {
		sent, _ = strconv.Atoi(m[1])
		received, _ = strconv.Atoi(m[2])
		sawStats = true
	}
	if m := pingLossRe.FindStringSubmatch(text); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			loss = v / 100
		}
	}
	return sent, received, loss, rtts, sawStats
}

// systemTraceroute 调用系统 traceroute 命令执行路由追踪。
func (r *Runner) systemTraceroute(ctx context.Context, target, ip string, maxHops int, timeout time.Duration) (model.ProbeResult, bool) {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	res.Data["target"] = target
	res.Data["resolved_ip"] = ip

	if runtime.GOOS == "windows" {
		return res, false
	}
	bin, err := exec.LookPath("traceroute")
	if err != nil {
		return res, false
	}

	perHop := timeout / 2
	if perHop < 300*time.Millisecond {
		perHop = 300 * time.Millisecond
	}
	if perHop > 3*time.Second {
		perHop = 3 * time.Second
	}
	overall := perHop*time.Duration(maxHops) + 2*time.Second
	if overall > 180*time.Second {
		overall = 180 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, overall)
	defer cancel()

	waitSec := int(math.Ceil(perHop.Seconds()))
	if waitSec < 1 {
		waitSec = 1
	}
	args := []string{"-n", "-m", strconv.Itoa(maxHops), "-q", "1", "-w", strconv.Itoa(waitSec), ip}

	out, runErr := exec.CommandContext(runCtx, bin, args...).CombinedOutput()
	text := string(out)

	hops, reached := parseSystemTraceroute(text, ip)
	res.Data["hops"] = hops
	res.Data["max_hops"] = maxHops
	res.Data["reached"] = reached
	res.Success = reached

	if len(hops) == 0 && runErr != nil {
		return res, false
	}
	if !reached {
		res.Error = fmt.Sprintf("在 %d 跳内未到达目标", maxHops)
		if len(hops) == 0 {
			res.Error = "系统 traceroute 无输出: " + summarizeOutput(text, runErr)
		}
	}
	return res, true
}

// parseSystemTraceroute 解析 macOS / Linux traceroute -n 的输出。
func parseSystemTraceroute(text, targetIP string) ([]traceHop, bool) {
	hops := make([]traceHop, 0)
	reached := false
	for _, line := range strings.Split(text, "\n") {
		m := traceHopRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ttl, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		rest := strings.TrimSpace(m[2])
		hop := traceHop{TTL: ttl, IP: "*"}
		if !strings.HasPrefix(rest, "*") {
			for _, tok := range strings.Fields(rest) {
				cand := strings.Trim(tok, "()")
				if net.ParseIP(cand) != nil {
					hop.IP = cand
					break
				}
			}
			if rm := traceRTTRe.FindStringSubmatch(rest); rm != nil {
				if v, err := strconv.ParseFloat(rm[1], 64); err == nil {
					hop.RTTMS = int64(math.Round(v))
				}
			}
		}
		if hop.IP == targetIP {
			hop.Reached = true
			reached = true
		}
		hops = append(hops, hop)
		if reached {
			break
		}
	}
	return hops, reached
}

// summarizeOutput 把命令输出压缩成一行，用于错误信息。
func summarizeOutput(text string, runErr error) string {
	msg := strings.Join(strings.Fields(text), " ")
	if msg == "" && runErr != nil {
		msg = runErr.Error()
	}
	if len(msg) > 200 {
		msg = msg[:200] + "..."
	}
	if msg == "" {
		msg = "未知错误"
	}
	return msg
}
