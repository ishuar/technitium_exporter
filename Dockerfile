# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# Build stage. It runs on the build machine's architecture and cross-compiles,
# so multi-architecture builds need no emulation.
# https://docs.docker.com/build/building/multi-platform/#cross-compilation
#
# Both base images are pinned by digest; Renovate updates tag and digest.
# Keep the Go version in step with the "go" line of go.mod.
FROM --platform=$BUILDPLATFORM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown
ARG BRANCH=unknown
# Time of the commit in seconds since 1970. It becomes the build date, so the
# same commit always gives the same binary. Without it, the current time is used.
# https://docs.docker.com/build/ci/github-actions/reproducible-builds/
ARG SOURCE_DATE_EPOCH

WORKDIR /src

# The modules are a layer of their own: it is rebuilt only when go.mod or
# go.sum change, and the layer cache of the CI can store it.
COPY go.mod go.sum ./
RUN go mod download && go mod verify

# The source is mounted, not copied, so it adds no layer. The cache mount keeps
# the compiler cache between local builds.
# https://docs.docker.com/build/cache/optimize/
RUN --mount=type=bind,target=. \
    --mount=type=cache,target=/root/.cache/go-build \
    BUILD_DATE="$(date -u -d "@${SOURCE_DATE_EPOCH:-$(date +%s)}" +%Y%m%d-%H:%M:%S)" && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -buildvcs=false \
    -ldflags "-s -w \
      -X 'github.com/prometheus/common/version.Version=${VERSION}' \
      -X 'github.com/prometheus/common/version.Revision=${REVISION}' \
      -X 'github.com/prometheus/common/version.Branch=${BRANCH}' \
      -X 'github.com/prometheus/common/version.BuildUser=docker' \
      -X 'github.com/prometheus/common/version.BuildDate=${BUILD_DATE}'" \
    -o /out/technitium_exporter .

# Runtime stage. BusyBox provides wget for container health checks.
# https://hub.docker.com/_/busybox
FROM busybox:1.37.0@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec

# The release workflow adds version, revision and creation time.
LABEL org.opencontainers.image.title="technitium_exporter" \
      org.opencontainers.image.description="Prometheus exporter for Technitium DNS Server" \
      org.opencontainers.image.source="https://github.com/ishuar/technitium_exporter" \
      org.opencontainers.image.licenses="Apache-2.0"

# CA certificates, for a Technitium URL that uses https.
# --link makes each layer independent of the layers below it, so a new base
# image does not invalidate it.
COPY --link --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --link --from=build /out/technitium_exporter /bin/technitium_exporter

EXPOSE 10064
# The user "nobody", written as numbers so that Kubernetes can check
# runAsNonRoot without reading /etc/passwd.
USER 65534:65534
ENTRYPOINT ["/bin/technitium_exporter"]
