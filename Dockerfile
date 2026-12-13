# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
#
# Image of the backend: the Go backend irrigationd (plan 5.3, pmss pattern),
# published as ghcr.io/noschvie/smart-irrigation-service. Go build
# stage, Debian slim runtime. The build stage runs on the build platform and
# cross-compiles, so a multi-arch build (linux/amd64, linux/arm64) needs
# emulation only for the runtime stage.
#
# The root file system can stay read-only: database and configuration file
# live in the volume /data (mount the directory, not single files: the
# configuration is written via a temporary file and rename).

FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/irrigationd ./cmd/irrigationd

FROM debian:trixie-slim
ARG VERSION=dev
LABEL org.opencontainers.image.version="${VERSION}"
# ca-certificates and tzdata are mandatory (pmss design 7.7).
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 1000 irrigation \
 && useradd -u 1000 -g irrigation -M -s /usr/sbin/nologin irrigation \
 && mkdir /data && chown 1000:1000 /data
COPY --from=build /out/irrigationd /usr/local/bin/
# UID/GID 1000 like the other container apps (#97); Compose can override
# it with user: "${USER_ID:-1000}:${GROUP_ID:-1000}".
USER 1000:1000
ENV IRRIGATION_LISTEN_ADDR=:3000 \
    IRRIGATION_WS_PORT=3001 \
    IRRIGATION_DB_PATH=/data/irrigation.db \
    IRRIGATION_CONFIG_FILE=/data/config.json \
    IRRIGATION_TIMEZONE=Europe/Vienna \
    TZ=Europe/Vienna
VOLUME /data
EXPOSE 3000 3001
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/irrigationd", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/irrigationd"]
