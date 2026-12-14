# QuickCE

轻量级网络拨测服务，使用 Go 语言开发。提供 **HTTP、Ping、TCP 端口、DNS 解析、路由追踪、IP 查询（IP.sb）** 六种探测能力，附带 RESTful API 和类 ITDOG 的多节点拨测 Web 工具箱，并支持分布式 Agent 节点。

## 特性

- **六种探测类型**：HTTP / Ping / TCP / DNS / Traceroute / IP 查询
- **多节点批量拨测**：一次请求自动派发到全部在线节点，按线路（电信/联通/移动等标签）筛选，表格化对比各节点结果 —— 类似 ITDOG 的体验
- **双运行模式**：Server 内置本地 worker 可单机使用；也可部署多个 Agent 做分布式拨测
- **RESTful API**：批量探测创建/查询/历史；单任务创建、查询、取消、删除；Agent 注册、心跳、任务拉取与结果上报
- **Web 工具箱**：按工具分栏、线路筛选、结果对比表、网络质量信号条、详情抽屉、历史记录、节点管理、本地网络环境（公网 IP / 归属地 / 浏览器信息 / WebRTC 内网地址 / 代理检测 / Google 等特殊网络连通性）
- **自动重连**：Server 重启后 Agent 自动重新注册，无需人工干预
- **零外部依赖**：仅使用 Go 标准库，单二进制交付（Web 界面通过 `embed` 内嵌）
- **多种部署方式**：单二进制、Docker、Docker Compose（单机 / 分布式）、systemd
- **长轮询调度**：Agent 通过长轮询实时获取任务，无需消息队列

## 架构

```
              ┌─────────────────────────────┐
              │        QuickCE Server       │
              │  ┌───────────┐ ┌──────────┐ │
  用户 ──────► │  │ RESTful   │ │ Web UI   │ │
 (浏览器/API)  │  │ API       │ │ (embed)  │ │
              │  └─────┬─────┘ └──────────┘ │
              │        │ 任务调度            │
              │  ┌─────▼──────┐             │
              │  │ 内存任务队列 │             │
              │  └──┬─────┬───┘             │
              │     │     │                  │
              │  ┌──▼──┐  │ 本地 worker      │
              │  │Agent│  │ (可选)           │
              │  │接入 │  └──► 本地探测       │
              │  └──┬──┘                    │
              └─────┼────────────────────────┘
                    │ 长轮询 (pull/ack/result)
        ┌───────────┼───────────┐
        ▼           ▼           ▼
   ┌────────┐  ┌────────┐  ┌────────┐
   │ Agent  │  │ Agent  │  │ Agent  │
   │ (探测) │  │ (探测) │  │ (探测) │
   └────────┘  └────────┘  └────────┘
```

## 快速开始

### 编译

```bash
cd QuickCE
make build
# 或手动：
go build -o bin/quickce-server ./cmd/server
go build -o bin/quickce-agent ./cmd/agent

# 交叉编译发布包（linux/darwin × amd64/arm64）
make release
# 安装到 /usr/local/bin
sudo make install
```

### 单机模式（内置本地 worker，开箱即用）

```bash
./bin/quickce-server -config configs/server.json
# 打开浏览器访问 http://127.0.0.1:8080
```

此时任务会由 Server 内置的 `local-worker` 执行，无需启动 Agent。

### 分布式模式

```bash
# 1) 启动 Server（可关闭本地 worker，强制由 Agent 执行）
./bin/quickce-server -addr :8080 -local=false

# 2) 在不同机器上启动多个 Agent
./bin/quickce-agent -server http://<server-ip>:8080 -name agent-beijing
./bin/quickce-agent -server http://<server-ip>:8080 -name agent-shanghai

# 3) 提交任务时可指定 agent_id，留空则自动调度
```

> **注意**：Ping 和 Traceroute 优先使用 ICMP 原始套接字，在 Linux/macOS 上通常需要 root 权限或 `CAP_NET_RAW`。如果以普通用户运行且无法创建原始套接字，会自动回退到系统自带的 `ping` / `traceroute` 命令（macOS 的 traceroute 带 setuid，普通用户可直接使用；Linux 下要求系统 `ping` 具备 `cap_net_raw` 或 setuid）。两者都不可用时才会返回明确的权限错误，其余四种探测不受影响。

## 部署

### Docker

```bash
# 构建镜像
make docker-build
# 或
docker build -t quickce:1.0.0 .

# 单容器运行（挂载配置 + NET_RAW）
docker run -d --name quickce \
  --restart unless-stopped \
  -p 8080:8080 \
  --cap-add NET_RAW \
  -v "$PWD/configs/server.json:/etc/quickce/server.json:ro" \
  quickce:1.0.0
```

镜像为多阶段构建，基于 Alpine，内置 `ping` / `traceroute` 作为回退，以非 root 用户 `quickce` 运行，并通过 `setcap cap_net_raw+ep` 保留 ICMP 原始套接字能力。容器需要 `NET_RAW` 能力（Docker 默认包含，Kubernetes 的 restricted 策略需显式添加）。

### Docker Compose

```bash
# 单机模式（Server 内置本地 worker）
make docker-up
# 等价于
docker compose up -d --build

# 查看日志 / 停止
docker compose logs -f
docker compose down
```

分布式模式（Server + 独立 Agent 容器）：

```bash
docker compose --profile distributed up -d --build
```

Agent 配置位于 `configs/agent.docker.json`，默认连接 `http://server:8080`，可修改名称与标签。常用变量：

| 变量 | 说明 | 默认值 |
|------|------|--------|
| `QUICKCE_PORT` | 宿主机映射端口 | `8080` |
| `QUICKCE_VERSION` | 镜像 tag / 版本号 | `1.0.0` |

### 二进制部署

```bash
# 1) 交叉编译并打包到 dist/
make release
ls dist/
# quickce_1.0.0_linux_amd64.tar.gz、quickce_1.0.0_linux_arm64.tar.gz ...

# 2) 安装二进制到 /usr/local/bin（支持 PREFIX / DESTDIR）
sudo make install

# 3) 安装 systemd 服务（自动创建 quickce 用户、安装配置与 unit）
sudo ./deploy/install.sh server   # 可选 server / agent / all
systemctl status quickce-server
```

手动部署：

```bash
sudo useradd --system --user-group --home-dir /var/lib/quickce --shell /sbin/nologin quickce
sudo install -d /etc/quickce
sudo install -m 0755 bin/quickce-server /usr/local/bin/
sudo install -m 0644 configs/server.json /etc/quickce/server.json
sudo install -m 0644 deploy/systemd/quickce-server.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now quickce-server
```

systemd unit 通过 `AmbientCapabilities=CAP_NET_RAW` 让非 root 进程使用原始 ICMP；若目标系统不支持 AmbientCapabilities，可改用 root 运行，或为二进制设置 `setcap cap_net_raw+ep`。

> 数据目前保存在内存中，重启后任务与节点信息会清空。生产环境如需持久化，可替换 `internal/server/store.go`。

## 配置

### Server（`configs/server.json`）

| 字段 | 说明 | 默认值 |
|------|------|--------|
| `listen_addr` | 监听地址 | `:8080` |
| `agent_timeout_ms` | Agent 心跳超时（毫秒） | `60000` |
| `max_tasks` | 任务数量上限，`0` 表示不限 | `10000` |
| `local_probe` | 是否启用内置本地 worker | `true` |
| `enable_tls` | 是否启用 HTTPS | `false` |
| `certificate_file` | TLS 证书路径 | - |
| `key_file` | TLS 私钥路径 | - |

命令行参数（`-addr`、`-local`、`-agent-timeout`、`-config`）会覆盖配置文件中的对应项。

### Agent（`configs/agent.json`）

| 字段 | 说明 | 默认值 |
|------|------|--------|
| `server_url` | Server 地址 | `http://127.0.0.1:8080` |
| `name` | Agent 名称 | 主机名 |
| `labels` | 自定义标签（如地域、环境） | - |
| `heartbeat_ms` | 心跳间隔（毫秒） | `15000` |
| `http_timeout_ms` | HTTP 请求超时（毫秒） | `30000` |

## RESTful API

Base URL: `http://<host>:8080/api/v1`

### 用户接口

#### 批量探测（多节点，推荐）

一次请求派发到多个节点，各节点独立执行，结果汇总对比。这是 Web 工具箱使用的核心接口。

```http
POST /api/v1/batch
Content-Type: application/json

{
  "type": "http",
  "target": "https://example.com",
  "options": { "method": "GET", "timeout_ms": 5000 },
  "labels": { "isp": "中国电信" }
}
```

- `agent_ids`：可选，显式指定节点 ID 列表
- `labels`：可选，按节点标签筛选（如 `{"isp":"中国电信","region":"北京"}`）。两者都不填则派发到全部在线节点
- 响应返回 `batch.id` 与 `node_count`，用下面的接口轮询结果：

```http
GET /api/v1/batch/{id}      # 批次详情，含各节点任务与结果（tasks 数组）
GET /api/v1/batch?limit=100 # 批次历史列表
```

`batch.status` 为 `running` 或 `completed`；每个 task 含 `status`、`result.success`、`result.data`（各探测类型字段见下表）。

#### 创建探测任务（单节点）
```http
POST /api/v1/tasks
Content-Type: application/json

{
  "type": "http",
  "target": "https://example.com",
  "options": {
    "timeout_ms": 3000,
    "method": "GET"
  },
  "agent_id": ""
}
```

`type` 可选值：`http` / `ping` / `tcp` / `dns` / `traceroute` / `ip`

`options` 按类型使用不同字段：

| 字段 | 适用类型 | 说明 | 默认值 |
|------|----------|------|--------|
| `timeout_ms` | 全部 | 超时（毫秒） | `3000` |
| `count` | ping | 发包次数 | `4` |
| `port` | tcp | 端口（也可写在 target 里 `host:port`） | `80` |
| `method` | http | HTTP 方法 | `GET` |
| `dns_type` | dns | `A`/`AAAA`/`MX`/`CNAME`/`TXT`/`NS` | `A` |
| `max_hops` | traceroute | 最大跳数 | `30` |

响应：
```json
{
  "success": true,
  "task": {
    "id": "task_20261214223000_ab12cd",
    "status": "pending",
    "request": { "...": "..." },
    "created_at": "2026-12-14T22:30:00Z"
  }
}
```

#### 其他用户接口

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/tasks?status=&type=&limit=100` | 任务列表 |
| `GET` | `/tasks/{id}` | 任务详情（含结果） |
| `POST` | `/tasks/{id}/cancel` | 取消任务 |
| `DELETE` | `/tasks/{id}` | 删除任务 |
| `GET` | `/agents` | Agent 列表 |
| `GET` | `/agents/{id}` | Agent 详情 |
| `GET` | `/stats` | 统计信息 |
| `GET` | `/localnet` | 访问者公网 IP、IP 版本、归属地及代理转发头（支持 `X-Forwarded-For` / `X-Real-IP`） |
| `GET` | `/health` | 健康检查（不含 `/api/v1` 前缀） |

### Agent 接口

| 方法 | 路径 | 说明 |
|------|------|------|
| `POST` | `/agents/register` | 注册，返回 `agent_id` |
| `POST` | `/agents/heartbeat` | 心跳（需 `X-QuickCE-AgentID` 头） |
| `GET` | `/agents/pull?wait=20` | 长轮询拉取任务 |
| `POST` | `/agents/tasks/{id}/ack` | 确认执行 |
| `POST` | `/agents/tasks/{id}/result` | 上报结果 |

所有 Agent 接口均需在请求头中携带 `X-QuickCE-AgentID`。

## API 调用示例

```bash
# 多节点批量 Ping（派发到全部在线节点）
curl -s -X POST http://127.0.0.1:8080/api/v1/batch \
  -H 'Content-Type: application/json' \
  -d '{"type":"ping","target":"1.1.1.1","options":{"count":4}}'
# 返回 batch.id 后查询结果：
curl -s http://127.0.0.1:8080/api/v1/batch/<批次ID>

# 仅中国电信节点做 TCP 测速
curl -s -X POST http://127.0.0.1:8080/api/v1/batch \
  -H 'Content-Type: application/json' \
  -d '{"type":"tcp","target":"example.com:443","labels":{"isp":"中国电信"}}'

# 单节点 HTTP 探测
curl -s -X POST http://127.0.0.1:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"type":"http","target":"https://example.com","options":{"timeout_ms":5000,"method":"GET"}}'

# Ping 探测（需权限）
curl -s -X POST http://127.0.0.1:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"type":"ping","target":"1.1.1.1","options":{"count":4}}'

# TCP 端口探测
curl -s -X POST http://127.0.0.1:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"type":"tcp","target":"example.com:443"}'

# DNS 解析
curl -s -X POST http://127.0.0.1:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"type":"dns","target":"example.com","options":{"dns_type":"MX"}}'

# IP 查询（本机出口 IP）
curl -s -X POST http://127.0.0.1:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"type":"ip"}'

# 查询任务结果（把 TASK_ID 替换为实际 ID）
curl -s http://127.0.0.1:8080/api/v1/tasks/TASK_ID
```

## 目录结构

```
QuickCE/
├── cmd/
│   ├── server/main.go        # Server 入口
│   └── agent/main.go         # Agent 入口
├── internal/
│   ├── model/                # 数据模型
│   ├── probe/                # 六种探测引擎
│   ├── server/               # 服务端：API、调度、存储、Web
│   │   └── web/              # Web 工具箱（index.html + app.js，embed）
│   ├── agent/                # Agent 客户端
│   └── version/              # 版本信息
├── configs/                  # 示例配置（含 Agent Docker 配置）
├── deploy/
│   ├── install.sh            # Linux / systemd 安装脚本
│   └── systemd/              # Server / Agent 服务单元
├── scripts/
│   └── release.sh            # 交叉编译与打包
├── Dockerfile                # 多阶段构建（Server + Agent）
├── docker-compose.yml        # 单机 / 分布式编排
├── Makefile
└── README.md
```

## 说明

- 任务与 Agent 数据当前存于内存，服务重启后清空。如需持久化，可接入 SQLite/Redis 替换 `internal/server/store.go`。
- IPv4 ICMP 用于 Ping/Traceroute；DNS 查询使用系统默认解析器。
- IP 查询调用 IP.sb（`https://api.ip.sb/jsonip` 与 `/geoip/{ip}`）。
