# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY . .

# VERSION 必须能在构建时覆盖：控制台的「检查更新」要拿它跟 GitHub release 比，
# 而 "docker" 解析不出 semver（parseSemver 失败 → 永远不提示新版本）。
#   docker compose build --build-arg VERSION=$(git describe --tags)
# 不传时保持 "docker"：明确表示「这个二进制不是按 tag 构建的」。
ARG VERSION=docker
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/deepaicode2api .

FROM alpine:3.20 AS ts
# 官方静态包：Alpine 3.20 的 tailscale 1.66 没有 --operator，容器里非 root 起不来。
ARG TARGETARCH=amd64
ARG TS_VERSION=1.106.4
# hadolint ignore=DL3018
RUN apk add --no-cache curl \
    && curl -fsSL "https://pkgs.tailscale.com/stable/tailscale_${TS_VERSION}_${TARGETARCH}.tgz" -o /tmp/ts.tgz \
    && tar -xzf /tmp/ts.tgz -C /tmp \
    && install -m 0755 "/tmp/tailscale_${TS_VERSION}_${TARGETARCH}/tailscale" /usr/local/bin/tailscale \
    && install -m 0755 "/tmp/tailscale_${TS_VERSION}_${TARGETARCH}/tailscaled" /usr/local/bin/tailscaled

FROM alpine:3.20 AS mm
# 住宅出口代理：号池的 PROXY_POOL 指向 127.0.0.1:1796x，所以 mihomo 必须跟网关同容器。
# 只在 /data/mihomo/config.yaml 存在时启动（见 docker-entrypoint.sh），没传配置时行为不变。
# shortcut: 只钉版本、不校验 sha256；要防供应链就补一条 sha256sum。
ARG TARGETARCH=amd64
ARG MIHOMO_VERSION=1.19.35
# hadolint ignore=DL3018
RUN apk add --no-cache curl \
    && curl -fsSL "https://github.com/MetaCubeX/mihomo/releases/download/v${MIHOMO_VERSION}/mihomo-linux-${TARGETARCH}-v${MIHOMO_VERSION}.gz" -o /tmp/mihomo.gz \
    && gunzip -f /tmp/mihomo.gz \
    && install -m 0755 /tmp/mihomo /usr/local/bin/mihomo

FROM alpine:3.20

# hadolint ignore=DL3018
RUN apk add --no-cache ca-certificates tzdata su-exec python3 curl \
    && adduser -D -u 10001 app \
    && mkdir -p /data /data/tailscale \
    && chown -R 10001:10001 /data

COPY --from=ts /usr/local/bin/tailscale /usr/local/bin/tailscale
COPY --from=ts /usr/local/bin/tailscaled /usr/local/bin/tailscaled
COPY --from=build /out/deepaicode2api /usr/local/bin/deepaicode2api
COPY --from=mm /usr/local/bin/mihomo /usr/local/bin/mihomo
COPY scripts/pool-heal.py /usr/local/bin/pool-heal.py
COPY scripts/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh /usr/local/bin/pool-heal.py

WORKDIR /app

# 不写 USER：tailscaled 需要 root 才能接受 `tailscale up`（Linux 上没有 operator
# 时只有 root 能改 prefs）。入口脚本起完 tailnet 后用 su-exec 把网关降权到 app(10001)。

ENV DEEPAI2API_HOST=0.0.0.0 \
    DEEPAI2API_PORT=10087 \
    DEEPAI2API_DATA_PATH=/data/deepaicode2api-data.json

VOLUME ["/data"]
EXPOSE 10087

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["deepaicode2api"]
