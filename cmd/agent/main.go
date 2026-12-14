// Command agent 启动 QuickCE 分布式探测节点。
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

	"github.com/quickce/quickce/internal/agent"
	"github.com/quickce/quickce/internal/version"
)

func main() {
	serverURL := flag.String("server", "http://127.0.0.1:8080", "Server 地址")
	name := flag.String("name", "", "Agent 名称（默认主机名）")
	configFile := flag.String("config", "", "JSON 配置文件路径")
	showVersion := flag.Bool("version", false, "显示版本信息")
	flag.Parse()

	if *showVersion {
		fmt.Println("QuickCE Agent", version.String())
		return
	}

	cfg := agent.DefaultConfig()
	cfg.ServerURL = *serverURL
	cfg.Name = *name

	if *configFile != "" {
		data, err := os.ReadFile(*configFile)
		if err != nil {
			log.Fatalf("读取配置文件失败: %v", err)
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			log.Fatalf("解析配置文件失败: %v", err)
		}
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "server":
				cfg.ServerURL = *serverURL
			case "name":
				cfg.Name = *name
			}
		})
	}

	logger := log.New(os.Stdout, "[quickce-agent] ", log.LstdFlags)
	ag, err := agent.New(cfg, logger)
	if err != nil {
		log.Fatalf("创建 Agent 失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("收到退出信号，正在停止 Agent...")
		cancel()
	}()

	if err := ag.Run(ctx); err != nil {
		log.Fatalf("Agent 运行失败: %v", err)
	}
}
