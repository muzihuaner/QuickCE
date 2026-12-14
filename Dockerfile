# syntax=docker/dockerfile:1

# ---------- 构建阶段 ----------
FROM golang:1.22-alpine AS builder

WORKDIR /src

# 先复制依赖清单，最大化利用构建缓存
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal

ARG VERSION=1.0.0
ENV CGO_ENABLED=0

RUN go build -trimpath \
        -ldflags "-s -w -X github.com/quickce/quickce/internal/version.Version=${VERSION}" \
        -o /out/quickce-server ./cmd/server \
 && go build -trimpath \
        -ldflags "-s -w -X github.com/quickce/quickce/internal/version.Version=${VERSION}" \
        -o /out/quickce-agent ./cmd/agent

# ---------- 运行阶段 ----------
FROM alpine:3.22

ARG VERSION=1.0.0
LABEL org.opencontainers.image.title="QuickCE" \
      org.opencontainers.image.description="Network probing toolbox: HTTP / Ping / TCP / DNS / Traceroute / IP" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/quickce/quickce"

# ca-certificates/tzdata：HTTPS 与 IP 归属地时区；iputils/traceroute：原始套接字不可用时的系统命令回退
RUN apk add --no-cache ca-certificates tzdata iputils traceroute \
 && apk add --no-cache --virtual .setcap libcap \
 && addgroup -S quickce \
 && adduser -S -G quickce -h /data -s /sbin/nologin quickce \
 && mkdir -p /data \
 && chown -R quickce:quickce /data

COPY --from=builder /out/quickce-server /usr/local/bin/quickce-server
COPY --from=builder /out/quickce-agent /usr/local/bin/quickce-agent

# 非 root 运行；文件能力让普通用户也能创建 ICMP 原始套接字。
# 容器需保留 NET_RAW 能力（Docker 默认包含；K8s restricted 策略需显式添加）。
RUN setcap cap_net_raw+ep /usr/local/bin/quickce-server \
 && setcap cap_net_raw+ep /usr/local/bin/quickce-agent \
 && apk del .setcap

USER quickce
WORKDIR /data

EXPOSE 8080

ENTRYPOINT ["quickce-server"]
CMD ["-addr", ":8080"]
