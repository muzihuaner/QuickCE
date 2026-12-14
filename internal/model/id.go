package model

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// 极端情况下的降级，使用时间保证 ID 仍然可用
		b = make([]byte, 8)
		t := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(t >> (8 * i))
		}
	}
	return hex.EncodeToString(b)[:n*2]
}
