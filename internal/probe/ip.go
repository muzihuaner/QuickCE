package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/quickce/quickce/internal/model"
)

// ipSBResponse IP.sb /jsonip 与 /geoip 的响应（字段做兼容处理）。
// ASN/IP 经纬度在不同端点可能返回数字或字符串，统一用 json.Number 兼容。
type ipSBResponse struct {
	IP              string      `json:"ip"`
	Country         string      `json:"country"`
	CountryCode     string      `json:"country_code"`
	Region          string      `json:"region"`
	City            string      `json:"city"`
	ISP             string      `json:"isp"`
	ASN             json.Number `json:"asn"`
	Org             string      `json:"org"`
	Organization    string      `json:"organization"`
	ASNOrganization string      `json:"asn_organization"`
	Timezone        string      `json:"timezone"`
	Latitude        json.Number `json:"latitude"`
	Longitude       json.Number `json:"longitude"`
}

func (r *Runner) ipProbe(ctx context.Context, target string, o model.ProbeOptions) model.ProbeResult {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	timeout := resolveTimeout(o)
	endpoint := r.IPQueryEndpoint
	if endpoint == "" {
		endpoint = "https://api.ip.sb/jsonip"
	}

	// 如果指定了 IP，查询该 IP 的归属信息
	if target != "" {
		if _, err := netip.ParseAddr(target); err != nil {
			res.Error = fmt.Sprintf("无效的 IP 地址: %s", target)
			return res
		}
		endpoint = strings.TrimSuffix(endpoint, "/jsonip") + "/geoip/" + target
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.Error = fmt.Sprintf("创建请求失败: %v", err)
		return res
	}
	req.Header.Set("User-Agent", "QuickCE/1.0")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: timeout}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Error = fmt.Sprintf("请求 IP.sb 失败: %v", err)
		return res
	}
	defer resp.Body.Close()
	res.Data["query_ms"] = time.Since(start).Milliseconds()
	res.Data["endpoint"] = endpoint
	res.Data["status_code"] = resp.StatusCode

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		res.Error = fmt.Sprintf("读取响应失败: %v", err)
		return res
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Error = fmt.Sprintf("IP.sb 返回状态码 %d: %s", resp.StatusCode, string(body))
		return res
	}

	var parsed ipSBResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		// 某些端点返回纯文本 IP
		text := strings.TrimSpace(string(body))
		if _, parseErr := netip.ParseAddr(text); parseErr == nil {
			parsed.IP = text
		} else {
			res.Error = fmt.Sprintf("解析 IP.sb 响应失败: %v", err)
			return res
		}
	}

	res.Success = true
	res.Data["ip"] = parsed.IP
	res.Data["country"] = parsed.Country
	res.Data["country_code"] = parsed.CountryCode
	res.Data["region"] = parsed.Region
	res.Data["city"] = parsed.City
	res.Data["isp"] = parsed.ISP
	org := parsed.Org
	if org == "" {
		org = parsed.Organization
	}
	res.Data["org"] = org
	res.Data["organization"] = parsed.Organization
	res.Data["asn_organization"] = parsed.ASNOrganization
	res.Data["timezone"] = parsed.Timezone
	// json.Number 为空时不能写入，否则序列化会产生非法数字字面量
	if parsed.ASN != "" {
		res.Data["asn"] = parsed.ASN
	}
	if parsed.Latitude != "" {
		res.Data["latitude"] = parsed.Latitude
	}
	if parsed.Longitude != "" {
		res.Data["longitude"] = parsed.Longitude
	}
	return res
}
