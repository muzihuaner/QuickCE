package probe

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/quickce/quickce/internal/model"
)

func (r *Runner) dnsProbe(ctx context.Context, target string, o model.ProbeOptions) model.ProbeResult {
	res := model.ProbeResult{Data: make(map[string]interface{})}
	timeout := resolveTimeout(o)

	domain := strings.TrimSuffix(target, ".")
	dnsType := strings.ToUpper(strings.TrimSpace(o.DNSType))
	if dnsType == "" {
		dnsType = "A"
	}

	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: timeout}
			return d.DialContext(ctx, "udp", "8.8.8.8:53")
		},
	}
	// 使用系统默认解析器（上面的自定义 resolver 固定走 8.8.8.8，作为备选）
	_ = resolver

	start := time.Now()
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var records []string
	var err error

	switch dnsType {
	case "A", "AAAA":
		var ips []net.IP
		ips, err = net.DefaultResolver.LookupIP(queryCtx, "ip", domain)
		if err == nil {
			for _, ip := range ips {
				if (dnsType == "A" && ip.To4() != nil) || (dnsType == "AAAA" && ip.To4() == nil) {
					records = append(records, ip.String())
				}
			}
		}
	case "MX":
		var mxs []*net.MX
		mxs, err = net.DefaultResolver.LookupMX(queryCtx, domain)
		for _, mx := range mxs {
			records = append(records, fmt.Sprintf("%s %d", strings.TrimSuffix(mx.Host, "."), mx.Pref))
		}
	case "CNAME":
		var cname string
		cname, err = net.DefaultResolver.LookupCNAME(queryCtx, domain)
		if err == nil {
			records = append(records, strings.TrimSuffix(cname, "."))
		}
	case "TXT":
		var txts []string
		txts, err = net.DefaultResolver.LookupTXT(queryCtx, domain)
		records = append(records, txts...)
	case "NS":
		var nss []*net.NS
		nss, err = net.DefaultResolver.LookupNS(queryCtx, domain)
		for _, ns := range nss {
			records = append(records, strings.TrimSuffix(ns.Host, "."))
		}
	default:
		res.Error = fmt.Sprintf("不支持的 DNS 记录类型: %s", dnsType)
		return res
	}

	res.Data["query_ms"] = time.Since(start).Milliseconds()
	res.Data["domain"] = domain
	res.Data["record_type"] = dnsType
	res.Data["records"] = records
	res.Data["record_count"] = len(records)

	if err != nil {
		res.Error = fmt.Sprintf("DNS 查询失败: %v", err)
		return res
	}
	if len(records) == 0 {
		res.Error = "未查询到记录"
		res.Data["nxdomain_or_empty"] = true
		return res
	}
	res.Success = true
	return res
}
