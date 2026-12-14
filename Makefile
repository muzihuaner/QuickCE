.PHONY: build server agent test clean run-server run-agent install release \
	docker-build docker-run docker-up docker-up-distributed docker-down docker-logs

GO ?= go
BIN_DIR := bin
VERSION ?= 1.0.0
LDFLAGS := -X github.com/quickce/quickce/internal/version.Version=$(VERSION)

# 镜像与部署参数
IMAGE ?= quickce
TAG ?= $(VERSION)
PORT ?= 8080
PREFIX ?= /usr/local
DESTDIR ?=
DIST_DIR := dist

# 源码或内嵌 Web 资源变化时重新编译
GO_SRC := go.mod $(shell find cmd internal -type f 2>/dev/null)

build: $(BIN_DIR)/quickce-server $(BIN_DIR)/quickce-agent

$(BIN_DIR)/quickce-server: $(GO_SRC)
	$(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/server

$(BIN_DIR)/quickce-agent: $(GO_SRC)
	$(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/agent

run-server:
	$(GO) run ./cmd/server -config configs/server.json

run-agent:
	$(GO) run ./cmd/agent -config configs/agent.json

test:
	$(GO) test ./... -v

# 安装到系统目录（默认 /usr/local/bin，可用 PREFIX/DESTDIR 覆盖）
install: build
	install -d "$(DESTDIR)$(PREFIX)/bin"
	install -m 0755 $(BIN_DIR)/quickce-server "$(DESTDIR)$(PREFIX)/bin/quickce-server"
	install -m 0755 $(BIN_DIR)/quickce-agent "$(DESTDIR)$(PREFIX)/bin/quickce-agent"

# 交叉编译并打包到 dist/
release:
	VERSION=$(VERSION) DIST=$(DIST_DIR) ./scripts/release.sh

# Docker
docker-build:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(TAG) .

docker-run: docker-build
	docker run -d --name quickce --restart unless-stopped \
		-p $(PORT):8080 --cap-add NET_RAW \
		-v "$$PWD/configs/server.json:/etc/quickce/server.json:ro" \
		$(IMAGE):$(TAG)

docker-up:
	docker compose up -d --build

docker-up-distributed:
	docker compose --profile distributed up -d --build

docker-down:
	docker compose down

docker-logs:
	docker compose logs -f

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)
