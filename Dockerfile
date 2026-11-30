# syntax=docker/dockerfile:1
#
# The daemon as a container: `nocturn serve` with the browser UI built in, on a distroless base with
# nothing else in it. Three stages, so neither Node nor the Go toolchain ships:
#
#   1. web  — the Angular bundle the browser UI serves (the same build mobile/ ships to the phones),
#             handed on through the `bundle` stage, which a release replaces with its tested build
#   2. go   — a static binary, the bundle embedded (internal/webui), CGO off
#   3. run  — the binary alone, as the distroless non-root user
#
# State lives in /data/nocturn-data (workspaces, the device registry, vaults): mount a volume there.
# Configuration is the environment, exactly as for a binary (.env.example lists it).
#
#   docker build --build-arg VERSION=0.5.0 -t nocturn .
#   docker run -p 8080:8080 -v nocturn-data:/data/nocturn-data --env-file .env nocturn

ARG NODE_IMAGE=node:24-alpine
ARG GO_IMAGE=golang:1.26-alpine
ARG RUN_IMAGE=gcr.io/distroless/static-debian12:nonroot

# The web and go stages run on the machine that builds (BUILDPLATFORM), whatever the image is for:
# the bundle is the same on every platform, and Go cross-compiles without cgo. Only the last stage is
# the target's, so an amd64 image built on an arm64 machine (or the reverse in CI) emulates nothing.
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web
WORKDIR /src/mobile
COPY mobile/package.json mobile/package-lock.json ./
# Install scripts stay off: the bundle needs none, and they are third-party code run at build time.
RUN npm ci --no-audit --no-fund --ignore-scripts
COPY mobile/ ./
RUN npm run build

# The bundle alone, as a stage of its own so a release can REPLACE it with the bundle it already built
# and tested (docker buildx --build-context bundle=<dir>): then the web stage above never runs, and
# the image ships the same bytes as the binaries.
FROM scratch AS bundle
COPY --from=web /src/mobile/dist/mobile/browser/ /

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go
WORKDIR /src
COPY go.mod go.sum go.work go.work.sum ./
COPY agentkit/ agentkit/
RUN go mod download
COPY . .
COPY --from=bundle / internal/webui/dist/
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/nocturn ./cmd/nocturn
# The data directory, made here because the run stage has no shell to make it: owned by distroless'
# nonroot user (65532), so the daemon can write to it and to a fresh volume Docker seeds from it.
RUN mkdir -p /out/data/nocturn-data

FROM ${RUN_IMAGE}
COPY --from=go /out/nocturn /usr/local/bin/nocturn
COPY --from=go --chown=65532:65532 /out/data /data
WORKDIR /data
EXPOSE 8080
# The binary is its own probe: distroless has no shell and no curl.
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 CMD ["nocturn", "health"]
ENTRYPOINT ["nocturn"]
CMD ["serve"]
