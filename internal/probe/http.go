package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/quickce/quickce/internal/model"
)

func (r *Runner) httpProbe(ctx context.Context, target string, o model.ProbeOptions) model.ProbeResult {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	timeout := resolveTimeout(o)

	method := strings.ToUpper(strings.TrimSpace(o.Method))
	if method == "" {
		method = http.MethodGet
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, normalizeTarget(target), nil)
	if err != nil {
		res.Error = fmt.Sprintf("创建 HTTP 请求失败: %v", err)
		return res
	}
	req.Header.Set("User-Agent", "QuickCE/1.0")
	req.Header.Set("Accept", "*/*")

	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true}, // 拨测允许自签名证书
			DisableCompression:    true,
			MaxIdleConns:          1,
			ResponseHeaderTimeout: timeout,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("重定向次数过多")
			}
			return nil
		},
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Error = fmt.Sprintf("HTTP 请求失败: %v", err)
		return res
	}
	defer resp.Body.Close()

	firstByteMS := time.Since(start).Milliseconds()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	totalMS := time.Since(start).Milliseconds()

	res.Success = resp.StatusCode >= 200 && resp.StatusCode < 400
	if !res.Success {
		res.Error = fmt.Sprintf("HTTP 状态码 %d", resp.StatusCode)
	}

	res.Data["url"] = req.URL.String()
	res.Data["method"] = method
	res.Data["status_code"] = resp.StatusCode
	res.Data["status"] = resp.Status
	res.Data["http_version"] = fmt.Sprintf("%d.%d", resp.ProtoMajor, resp.ProtoMinor)
	res.Data["ttfb_ms"] = firstByteMS
	res.Data["total_ms"] = totalMS
	res.Data["remote_addr"] = resp.Request.URL.Host
	res.Data["content_length"] = resp.ContentLength
	res.Data["content_type"] = resp.Header.Get("Content-Type")
	res.Data["server"] = resp.Header.Get("Server")
	res.Data["location"] = resp.Header.Get("Location")

	headers := make(map[string]string)
	for k, v := range resp.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}
	res.Data["headers"] = headers

	if readErr != nil && readErr != io.EOF {
		res.Data["body_read_error"] = readErr.Error()
	}
	res.Data["body"] = string(body)
	if len(body) >= maxResponseBytes {
		res.Data["body_truncated"] = true
	}
	return res
}
