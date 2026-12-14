#!/usr/bin/env bash
# 交叉编译并打包 QuickCE 发布文件到 dist/
# 用法: VERSION=1.0.0 ./scripts/release.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-1.0.0}"
DIST="${DIST:-dist}"
PLATFORMS="${PLATFORMS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64}"
LDFLAGS="-s -w -X github.com/quickce/quickce/internal/version.Version=${VERSION}"

rm -rf "$DIST"
mkdir -p "$DIST"

for platform in $PLATFORMS; do
  os="${platform%/*}"
  arch="${platform#*/}"
  name="quickce_${VERSION}_${os}_${arch}"
  out="$DIST/$name"
  mkdir -p "$out/configs" "$out/deploy/systemd"

  echo "==> 构建 $os/$arch"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/quickce-server" ./cmd/server
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/quickce-agent" ./cmd/agent

  cp README.md "$out/"
  cp configs/server.json configs/agent.json "$out/configs/"
  cp deploy/install.sh "$out/deploy/"
  cp deploy/systemd/quickce-server.service deploy/systemd/quickce-agent.service "$out/deploy/systemd/"

  tar -C "$DIST" -czf "$DIST/$name.tar.gz" "$name"
  rm -rf "$out"
done

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$DIST" && sha256sum ./*.tar.gz > SHA256SUMS)
else
  (cd "$DIST" && shasum -a 256 ./*.tar.gz > SHA256SUMS)
fi

echo "==> 发布包已生成到 $DIST/"
ls -lh "$DIST"
