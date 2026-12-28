# syntax=docker/dockerfile:1

# Stage 1: compile. This stage has the Go toolchain and source code, and is
# thrown away. It runs on the build machine's own platform, so building an
# amd64 image for Cloud Run on an Apple Silicon Mac stays fast.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src

# Dependencies change rarely. Copying these files first lets Docker reuse the
# downloaded modules when only the code changes.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ARG TARGETOS TARGETARCH
# CGO_ENABLED=0 produces binaries that need no system libraries.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    mkdir /out && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/server ./cmd/migrate

# Stage 2: the image that ships. Distroless has CA certificates and a non-root
# user, but no shell or package manager for an attacker to use.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/ /app/

EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 CMD ["/app/server", "healthcheck"]

# The JSON form runs the server directly as process 1, so it receives SIGTERM
# and can shut down gracefully. A shell in between would swallow the signal.
ENTRYPOINT ["/app/server"]
