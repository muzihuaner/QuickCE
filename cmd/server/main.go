// Command server 启动 QuickCE 中心服务端。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/quickce/quickce/internal/server"
	"github.com/quickce/quickce/internal/version"
)

func main() {
	addr := flag.String("addr", ":8080", "监听地址")
	configFile := flag.String("config", "", "JSON 配置文件路径")
	localProbe := flag.Bool("local", true, "是否启用内置本地探测 worker")
	agentTimeout := flag.Duration("agent-timeout", 60*time.Second, "Agent 超时时间")
	showVersion := flag.Bool("version", false, "显示版本信息")
	flag.Parse()

	if *showVersion {
		fmt.Println("QuickCE Server", version.String())
		return
	}

	cfg := server.DefaultConfig()
	cfg.ListenAddr = *addr
	cfg.LocalProbe = *localProbe
	cfg.AgentTimeout = *agentTimeout

	// 加载配置文件（命令行参数优先）
	if *configFile != "" {
		data, err := os.ReadFile(*configFile)
		if err != nil {
			log.Fatalf("读取配置文件失败: %v", err)
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			log.Fatalf("解析配置文件失败: %v", err)
		}
		// 命令行显式指定时覆盖配置文件
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "addr":
				cfg.ListenAddr = *addr
			case "local":
				cfg.LocalProbe = *localProbe
			case "agent-timeout":
				cfg.AgentTimeout = *agentTimeout
			}
		})
	}

	srv := server.New(cfg)

	// 优雅关闭
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("收到退出信号，正在关闭服务...")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("关闭服务出错: %v", err)
		}
	}()

	if err := srv.Start(); err != nil && err.Error() != "http: Server closed" {
		log.Fatalf("服务启动失败: %v", err)
	}
}
