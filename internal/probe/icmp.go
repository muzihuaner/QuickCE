package probe

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"time"
)

// ICMP 消息类型
const (
	icmpEchoReply    = 0
	icmpEchoRequest  = 8
	icmpTimeExceeded = 11
	icmpDestUnreach  = 3
)

// checksum 计算 ICMP 校验和（Internet Checksum）
func checksum(data []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(data[i : i+2]))
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for (sum >> 16) > 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

// icmpID 使用进程 PID 作为 ICMP 标识符（取低 16 位）
func icmpID() int {
	return os.Getpid() & 0xffff
}

// buildEchoRequest 构造 ICMP Echo Request 报文
func buildEchoRequest(id, seq int, payload []byte) []byte {
	msg := make([]byte, 8+len(payload))
	msg[0] = icmpEchoRequest
	msg[1] = 0
	binary.BigEndian.PutUint16(msg[4:6], uint16(id))
	binary.BigEndian.PutUint16(msg[6:8], uint16(seq))
	copy(msg[8:], payload)
	binary.BigEndian.PutUint16(msg[2:4], checksum(msg))
	return msg
}

// isEchoReplyTo 判断是否为期望的 Echo Reply
func isEchoReplyTo(msg []byte, id, seq int) bool {
	if len(msg) < 8 || msg[0] != icmpEchoReply {
		return false
	}
	return int(binary.BigEndian.Uint16(msg[4:6])) == id &&
		int(binary.BigEndian.Uint16(msg[6:8])) == seq
}

// newICMPConn 建立 ICMP 原始套接字。
// Linux/macOS 通常需要 root 或 CAP_NET_RAW 权限。
func newICMPConn() (net.PacketConn, error) {
	conn, err := net.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return nil, fmt.Errorf("无法创建 ICMP 套接字（需要 root/管理员权限或 CAP_NET_RAW）: %w", err)
	}
	return conn, nil
}

// rttFromPayload 从 payload 中取出发送时间并计算 RTT
func rttFromPayload(payload []byte) (time.Duration, bool) {
	if len(payload) < 8 {
		return 0, false
	}
	ns := binary.BigEndian.Uint64(payload[0:8])
	return time.Since(time.Unix(0, int64(ns))), true
}
