package server

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed web/*
var webFS embed.FS

// handleRoot 提供 Web 管理界面（单页应用）
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	// API 路径不在此处理（已由更具体的路由匹配），仅服务静态资源
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}

	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		data, err := webFS.ReadFile("web/index.html")
		if err != nil {
			http.Error(w, "界面资源缺失", http.StatusInternalServerError)
			return
		}
		w.Write(data)
		return
	}

	// 其他静态文件
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		http.Error(w, "内部错误", http.StatusInternalServerError)
		return
	}
	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
}
