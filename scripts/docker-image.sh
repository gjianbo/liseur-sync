#!/usr/bin/env bash
# Build the deployment image. Two modes:
#   scripts/docker-image.sh push   build multi-arch and push to $IMAGE
#   scripts/docker-image.sh save   build one platform into liseur-sync-image.tar
#
# The tag carries the commit so /healthz can name the build that answers.
set -euo pipefail

MODE=${1:-push}
IMAGE=${IMAGE:-ghcr.io/gjianbo/liseur-sync}
PLATFORMS=${PLATFORMS:-linux/amd64}
REV=$(git rev-parse HEAD)
VER=${VERSION:-dev-$(git rev-parse --short HEAD)}
OUT=${OUT:-liseur-sync-image.tar}
BUILDER=${BUILDER:-}

build_args=(--build-arg "VERSION=$VER" --build-arg "REVISION=$REV")

bx() {
  if [[ -n "$BUILDER" ]]; then
    docker buildx build --builder "$BUILDER" "$@"
  else
    docker buildx build "$@"
  fi
}

case "$MODE" in
  push)
    # The plain docker driver cannot push more than one platform; a
    # docker-container builder can. Create one if none was supplied.
    BUILDER=${BUILDER:-liseur-build}
    docker buildx inspect "$BUILDER" >/dev/null 2>&1 || \
      docker buildx create --name "$BUILDER" --driver docker-container --use
    bx --platform "$PLATFORMS" "${build_args[@]}" \
       -t "$IMAGE:$VER" -t "$IMAGE:latest" --push .
    printf 'pushed %s:%s and %s:latest\n' "$IMAGE" "$VER" "$IMAGE"
    ;;
  save)
    # The docker driver does not support -o type=docker,dest=... .
    # --load into the local image store, then docker save, works everywhere.
    P=${PLATFORMS%%,*}
    bx --platform "$P" "${build_args[@]}" -t "$IMAGE:$VER" --load .
    docker save "$IMAGE:$VER" -o "$OUT"
    printf 'wrote %s (%s -> docker load)\n' "$OUT" "$P"
    ;;
  *)
    echo "usage: $0 [push|save]" >&2; exit 2
    ;;
esac