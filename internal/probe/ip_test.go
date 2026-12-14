package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/quickce/quickce/internal/model"
)

// IP.sb /geoip 返回的 asn、latitude、longitude 是数字，organization 字段名也与 org 不同，
// 这里用真实响应结构做回归测试，避免再次因类型/字段名不匹配导致归属查询失败。
const sampleGeoIPResponse = `{"region":"California","organization":"Google","isp":"Google",` +
	`"city":"Mountain View","asn_organization":"Google LLC","asn":15169,` +
	`"latitude":37.751,"ip":"8.8.8.8","country":"United States",` +
	`"country_code":"US","longitude":-97.822}`

func TestIPProbeGeoLookup(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sampleGeoIPResponse))
	}))
	defer srv.Close()

	r := NewRunner()
	r.IPQueryEndpoint = srv.URL + "/jsonip"

	res := r.Run(context.Background(), model.ProbeRequest{
		Type:   model.ProbeIP,
		Target: "8.8.8.8",
		Options: model.ProbeOptions{
			Timeout: 5 * time.Second,
		},
	})
	if !res.Success {
		t.Fatalf("归属查询应成功，实际错误: %s", res.Error)
	}
	if gotPath != "/geoip/8.8.8.8" {
		t.Errorf("请求路径 = %q, 期望 /geoip/8.8.8.8", gotPath)
	}

	if got := res.Data["ip"]; got != "8.8.8.8" {
		t.Errorf("ip = %v, 期望 8.8.8.8", got)
	}
	if got := res.Data["country"]; got != "United States" {
		t.Errorf("country = %v", got)
	}
	if got := res.Data["isp"]; got != "Google" {
		t.Errorf("isp = %v", got)
	}
	// organization 应回退填充到 org，供前端统一展示
	if got := res.Data["org"]; got != "Google" {
		t.Errorf("org = %v, 期望 Google", got)
	}
	if got := res.Data["asn_organization"]; got != "Google LLC" {
		t.Errorf("asn_organization = %v", got)
	}

	assertNumber := func(key, want string) {
		t.Helper()
		n, ok := res.Data[key].(json.Number)
		if !ok {
			t.Fatalf("%s 类型 = %T, 期望 json.Number", key, res.Data[key])
		}
		if n.String() != want {
			t.Errorf("%s = %s, 期望 %s", key, n, want)
		}
	}
	assertNumber("asn", "15169")
	assertNumber("latitude", "37.751")
	assertNumber("longitude", "-97.822")
}

func TestIPProbeLocalIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jsonip" {
			t.Errorf("请求路径 = %q, 期望 /jsonip", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ip":"203.0.113.7"}`))
	}))
	defer srv.Close()

	r := NewRunner()
	r.IPQueryEndpoint = srv.URL + "/jsonip"

	res := r.Run(context.Background(), model.ProbeRequest{Type: model.ProbeIP})
	if !res.Success {
		t.Fatalf("本机 IP 查询应成功，实际错误: %s", res.Error)
	}
	if got := res.Data["ip"]; got != "203.0.113.7" {
		t.Errorf("ip = %v", got)
	}
	// 该端点不返回数字字段时，不应写入空的 json.Number（否则序列化会出错）
	for _, key := range []string{"asn", "latitude", "longitude"} {
		if _, exists := res.Data[key]; exists {
			t.Errorf("空字段 %s 不应写入 data", key)
		}
	}
}

func TestIPProbeInvalidTarget(t *testing.T) {
	r := NewRunner()
	res := r.Run(context.Background(), model.ProbeRequest{Type: model.ProbeIP, Target: "not-an-ip"})
	if res.Success {
		t.Fatal("非法 IP 应返回失败")
	}
	if res.Error == "" {
		t.Fatal("非法 IP 应返回错误信息")
	}
}
