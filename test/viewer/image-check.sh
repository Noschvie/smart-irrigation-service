#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
#
# Start check of a viewer image (Dockerfile.viewer) on one platform, used by
# the CI (conformance.yml, job "Viewer image") and by the release workflow
# for every pushed image (plan step 10, acceptance D01, D02 and S06 of
# docs/WEB-GUI-SPEZIFIKATION.md):
#
#   - architecture, version and non-root user of the image,
#   - no start without Keycloak configuration or with a callback URL that
#     does not end on BASE_PATH/auth/callback,
#   - start with a read-only root file system against a simulated Keycloak
#     (test/viewer/keycloak_mock.py), configured only at run time,
#   - /healthz without login in the root and below the base path,
#   - anonymous views go to the Keycloak login, anonymous REST and
#     WebSocket requests get 401,
#   - the built-in health check reports "healthy".
#
# Usage: test/viewer/image-check.sh IMAGE PLATFORM VERSION
#   e.g. test/viewer/image-check.sh smart-irrigation-viewer:ci linux/arm64 ci
# A foreign platform needs QEMU (docker/setup-qemu-action). The container
# runs in the host network and needs two free host ports, set by environment:
#
#   VIEWER_PORT    port of the viewer (default 8080), passed to the container
#                  as IRRIGATION_VIEWER_LISTEN_ADDR=:VIEWER_PORT
#   KEYCLOAK_PORT  port of the simulated Keycloak (default 18081)
#
#   e.g. VIEWER_PORT=8090 test/viewer/image-check.sh IMAGE linux/arm64 ci

set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "usage: $0 IMAGE PLATFORM VERSION" >&2
  exit 2
fi
image=$1
platform=$2
version=$3
arch=${platform#linux/}
here=$(cd "$(dirname "$0")" && pwd)
name=viewer-check-$arch
viewer_port=${VIEWER_PORT:-8080}
keycloak_port=${KEYCLOAK_PORT:-18081}
for p in "$viewer_port" "$keycloak_port"; do
  case "$p" in
    "" | *[!0-9]*) echo "invalid port '$p' (VIEWER_PORT, KEYCLOAK_PORT)" >&2; exit 2 ;;
  esac
done
if [ "$viewer_port" = "$keycloak_port" ]; then
  echo "VIEWER_PORT and KEYCLOAK_PORT must differ" >&2; exit 2
fi
keycloak=http://127.0.0.1:$keycloak_port
issuer=$keycloak/realms/test
base=http://127.0.0.1:$viewer_port

log() { echo "== $platform: $*"; }

keycloak_pid=
cleanup() {
  docker rm -f "$name" > /dev/null 2>&1 || true
  if [ -n "$keycloak_pid" ]; then kill "$keycloak_pid" > /dev/null 2>&1 || true; fi
}
trap cleanup EXIT

run() { docker run --rm --platform "$platform" "$@"; }

log "image, version and user"
got=$(docker image inspect -f '{{.Architecture}}' "$image")
if [ "$got" != "$arch" ]; then
  echo "image architecture is '$got', expected '$arch'" >&2; exit 1
fi
got=$(run "$image" version)
if [ "$got" != "$version" ]; then
  echo "image version is '$got', expected '$version'" >&2; exit 1
fi
user=$(docker image inspect -f '{{.Config.User}}' "$image")
case "$user" in
  "" | root | 0 | 0:* | root:*) echo "image runs as root ('$user')" >&2; exit 1 ;;
esac
if [ "$user" != "1000:1000" ]; then
  echo "image user is '$user', expected '1000:1000'" >&2; exit 1
fi

log "no start without Keycloak configuration"
if run "$image" > refused.log 2>&1; then
  echo "viewer started without OIDC configuration" >&2; exit 1
fi
grep -q IRRIGATION_OIDC_ISSUER_URL refused.log

log "no start with a callback URL outside BASE_PATH"
if run -e IRRIGATION_BASE_PATH=/irrigation \
  -e IRRIGATION_OIDC_ISSUER_URL="$issuer" \
  -e IRRIGATION_OIDC_CLIENT_SECRET=ci-secret \
  -e IRRIGATION_OIDC_CALLBACK_URL="$base/auth/callback" \
  "$image" > refused.log 2>&1; then
  echo "viewer started with a callback URL outside BASE_PATH" >&2; exit 1
fi
grep -q IRRIGATION_OIDC_CALLBACK_URL refused.log
rm -f refused.log

log "start against the simulated Keycloak"
python3 "$here/keycloak_mock.py" "$keycloak_port" > "keycloak-$arch.log" 2>&1 &
keycloak_pid=$!
for _ in $(seq 1 30); do
  if curl -fsS "$issuer/.well-known/openid-configuration" > /dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "$issuer/.well-known/openid-configuration" > /dev/null

# Configuration only at run time: nothing of it is in the image.
docker run -d --name "$name" --platform "$platform" --network host --read-only \
  -e IRRIGATION_VIEWER_LISTEN_ADDR=":$viewer_port" \
  -e IRRIGATION_BASE_PATH=/irrigation \
  -e IRRIGATION_OIDC_ISSUER_URL="$issuer" \
  -e IRRIGATION_OIDC_CLIENT_SECRET=ci-secret \
  -e IRRIGATION_OIDC_CALLBACK_URL="$base/irrigation/auth/callback" \
  -e IRRIGATION_OIDC_COOKIE_SECURE=false \
  "$image" > /dev/null
ok=0
for _ in $(seq 1 60); do
  if curl -fsS "$base/healthz" > /dev/null 2>&1; then ok=1; break; fi
  sleep 1
done
docker logs "$name"
test "$ok" = 1

log "HTTP and OIDC reachability"
curl -fsS "$base/healthz"
echo
curl -fsS "$base/irrigation/healthz"
echo
# Anonymous views go to the login below BASE_PATH, which starts the
# Keycloak flow at the authorization endpoint of the simulated realm; no
# content is released.
headers=$(curl -s -o /dev/null -D - "$base/irrigation/")
echo "$headers" | head -n 1 | grep -q ' 302'
echo "$headers" | grep -i '^location:' | grep -q ' /irrigation/auth/login'
headers=$(curl -s -o /dev/null -D - "$base/irrigation/auth/login?return=%2F")
echo "$headers" | head -n 1 | grep -q ' 302'
echo "$headers" | grep -i '^location:' | grep -q "$keycloak/authorize?"
# The cookie of the login attempt is limited to BASE_PATH.
echo "$headers" | grep -i '^set-cookie:' | grep -qi 'path=/irrigation'
if echo "$headers" | grep -i '^set-cookie:' | grep -vi 'path=/irrigation' | grep -q .; then
  echo "cookie outside BASE_PATH" >&2; exit 1
fi
# Anonymous REST and WebSocket requests get 401 and never reach the backend.
test "$(curl -s -o /dev/null -w '%{http_code}' "$base/irrigation/api/zones")" = 401
test "$(curl -s -o /dev/null -w '%{http_code}' -H "Origin: $base" "$base/irrigation/ws")" = 401

log "built-in health check"
status=
for _ in $(seq 1 40); do
  status=$(docker inspect -f '{{.State.Health.Status}}' "$name")
  [ "$status" = healthy ] && break
  sleep 3
done
test "$status" = healthy
log "ok"
