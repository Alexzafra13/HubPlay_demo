# ═══════════════════════════════════════════
# Stage 1: Build frontend
# ═══════════════════════════════════════════
# Bases pineadas por digest (tag + @sha256): el tag documenta la
# intención, el digest hace el build reproducible y a prueba de
# re-publicaciones del tag. Dependabot (ecosistema docker) los bumpea.
# --platform=$BUILDPLATFORM: los stages de BUILD corren nativos en la
# arquitectura del builder y cross-compilan al destino — sin esto, el
# build arm64 del CI corría ENTERO bajo emulación QEMU (Go + Node
# emulados ≈ 15-20 min por run). Solo los stages de runtime (apk/apt
# install, segundos) se ejecutan en la arquitectura destino.
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:c20202e30389495313c0525dea9595a486ff2b09dda6bdf40bf95706e2498a54 AS frontend

# corepack baja la versión de pnpm que fija package.json.
RUN corepack enable

WORKDIR /web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile
COPY web/ .
RUN pnpm run build

# ═══════════════════════════════════════════
# Stage 2: Build backend
# ═══════════════════════════════════════════
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS backend
# GOTOOLCHAIN=auto lets Go fetch the exact toolchain go.mod requires
# if a future bump outpaces this base image. Plug-and-play for prod.
ENV GOTOOLCHAIN=auto

ARG VERSION=dev
# COMMIT y BUILD_DATE los pasa el workflow; el log de arranque y
# `hubplay --version` decían "commit none".
ARG COMMIT=none
ARG BUILD_DATE=unknown

WORKDIR /src

# GOPROXY fallback chain: try the official proxy first, then a public
# mirror, finally fall back to direct VCS. Buys us resilience against
# transient `proxy.golang.org` outages (GOAWAY frames during their
# rolling restarts) on multi-arch builds where the QEMU emulation
# slowdown widens the window. Each entry is tried in order; `direct`
# at the end means "skip the proxy and clone the module's repo
# straight" so a hard outage doesn't gate the build.
ENV GOPROXY=https://proxy.golang.org,https://goproxy.cn,direct
ENV GOSUMDB=sum.golang.org

COPY go.mod go.sum ./
# Up to 3 attempts with linear backoff (5s, 10s) so a single GOAWAY
# on a heavy module (modernc.org/libc weighs ~50 MB) doesn't fail
# the whole stage. The `until/exit 1` shape — instead of a for-loop
# with `break` — propagates the final attempt's exit code so a
# legitimate auth/checksum failure still fails the build instead of
# being silently swallowed by a `done && ...` chain.
RUN --mount=type=cache,target=/go/pkg/mod \
    set -e; \
    n=0; \
    until go mod download; do \
        n=$((n+1)); \
        if [ "$n" -ge 3 ]; then \
            echo "go mod download failed after $n attempts"; exit 1; \
        fi; \
        echo "go mod download attempt $n failed; retrying in $((n * 5))s..."; \
        sleep $((n * 5)); \
    done; \
    go mod verify

# Copy only what the Go build needs
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY migrations.go ./

# Inject built frontend for go:embed
COPY --from=frontend /web/dist ./web/dist

# TARGETOS/TARGETARCH los inyecta buildx según --platform del build.
# CGO_ENABLED=0 hace la cross-compilación trivial (binario estático).
ARG TARGETOS TARGETARCH
# Claves de proyecto de TMDb y fanart.tv (secretos del repo en CI). Van
# como secret mount y no como ARG para que no queden en el historial de
# la imagen; sin ellas el build sale igual y el admin pone su clave.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=secret,id=tmdb_api_key \
    --mount=type=secret,id=fanart_api_key \
    TMDB_KEY="$(cat /run/secrets/tmdb_api_key 2>/dev/null || true)" && \
    FANART_KEY="$(cat /run/secrets/fanart_api_key 2>/dev/null || true)" && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE} \
        -X hubplay/internal/provider.BuiltinTMDbKey=${TMDB_KEY} \
        -X hubplay/internal/provider.BuiltinFanartKey=${FANART_KEY}" \
      -o /hubplay ./cmd/hubplay

# ═══════════════════════════════════════════
# Stage 3: Runtime — VAAPI + QSV hardware transcoding
#
#   docker build --target hwaccel -t hubplay:hwaccel .
#
# Runtime:
#   docker run --device /dev/dri:/dev/dri hubplay:hwaccel
# ═══════════════════════════════════════════
FROM ubuntu:24.04@sha256:786a8b558f7be160c6c8c4a54f9a57274f3b4fb1491cf65146521ae77ff1dc54 AS hwaccel

RUN apt-get update && apt-get install -y --no-install-recommends \
    ffmpeg \
    libchromaprint-tools \
    ca-certificates \
    tzdata \
    tini \
    wget \
    # VAAPI (Intel/AMD)
    libva2 \
    libva-drm2 \
    va-driver-all \
    mesa-va-drivers \
    # Intel QSV
    intel-media-va-driver-non-free \
    libmfx1 \
    # OpenCL (HDR tone-mapping)
    ocl-icd-libopencl1 \
    intel-opencl-icd \
    && rm -rf /var/lib/apt/lists/*

RUN groupadd -f render && \
    useradd -r -s /sbin/nologin -G video,render hubplay

COPY --from=backend /hubplay /usr/local/bin/hubplay
RUN mkdir -p /config /cache && chown hubplay:hubplay /config /cache

ENV HUBPLAY_STREAMING_CACHE_DIR=/cache
ENV HUBPLAY_CONFIG=/config/hubplay.yaml

USER hubplay
EXPOSE 8096

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -qO /dev/null http://localhost:8096/api/v1/health || exit 1

VOLUME ["/config", "/cache"]
# tini como PID 1: reapea los ffmpeg/ffprobe huérfanos (un server de
# transcoding spawnea muchos) y reenvía SIGTERM para el shutdown graceful
# de 30s. Sin él los zombies se acumulan en un box de larga vida.
ENTRYPOINT ["tini", "--", "hubplay"]
CMD ["--config", "/config/hubplay.yaml"]

# ═══════════════════════════════════════════
# Stage 4 (default): Runtime — lightweight, software transcoding
#
#   docker build -t hubplay .
# ═══════════════════════════════════════════
# ffmpeg 8.1 (Alpine 3.24).
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

RUN apk add --no-cache \
    ffmpeg \
    chromaprint \
    ca-certificates \
    tzdata \
    tini

RUN adduser -D -s /sbin/nologin hubplay

COPY --from=backend /hubplay /usr/local/bin/hubplay
RUN mkdir -p /config /cache && chown hubplay:hubplay /config /cache

ENV HUBPLAY_STREAMING_CACHE_DIR=/cache
ENV HUBPLAY_CONFIG=/config/hubplay.yaml

USER hubplay
EXPOSE 8096

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -qO /dev/null http://localhost:8096/api/v1/health || exit 1

VOLUME ["/config", "/cache"]
# tini como PID 1: reapea los ffmpeg/ffprobe huérfanos (un server de
# transcoding spawnea muchos) y reenvía SIGTERM para el shutdown graceful
# de 30s. Sin él los zombies se acumulan en un box de larga vida.
ENTRYPOINT ["tini", "--", "hubplay"]
CMD ["--config", "/config/hubplay.yaml"]
