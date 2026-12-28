# FibCalc reproducible multi-arch container build image.
#
# Two-stage build:
#  1. builder — native cross-compilation on $BUILDPLATFORM with CGO disabled
#     (no `gmp` build tag, no external OS package install). Profile-guided
#     optimisation consumes cmd/fibcalc/default.pgo automatically (-pgo=auto)
#     and builds deterministically with -trimpath -buildvcs=false.
#  2. runtime — distroless minimal multi-arch base shipping only the static
#     binary plus LICENSE and NOTICE (EVAL-01).
#
# Parity of the three -X version symbols with CPU/Makefile is mechanically
# enforced by DockerfileMakefileLdflagsParity (audit STR-02) in
# internal/invariants_test.go.
#
# .dockerignore excludes .git, so `git describe` cannot run inside the build.
# Pass deterministic identity values derived from SOURCE_DATE_EPOCH:
#
#   SOURCE_DATE_EPOCH="$(git log -1 --pretty=%ct)"
#   BUILD_DATE="$(date -u -d "@${SOURCE_DATE_EPOCH}" +%Y-%m-%dT%H:%M:%SZ)"
#   docker buildx build --platform linux/amd64,linux/arm64 \
#     --build-arg VERSION="$(git describe --tags --always --dirty)" \
#     --build-arg COMMIT="$(git rev-parse --short HEAD)" \
#     --build-arg BUILD_DATE="${BUILD_DATE}" \
#     -t fibcalc:local .

# Base pinned by multi-arch OCI index digest (SEC-04, closed 2026-09-07).
# Provenance: resolved by CI job `docker` run 34135480664 via
#   docker buildx imagetools inspect golang:1.26-bookworm --format '{{.Manifest.Digest}}'
# MediaType `application/vnd.oci.image.index.v1+json` (linux/amd64, arm64/v8, ...).
FROM --platform=$BUILDPLATFORM golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81 AS builder

ARG TARGETOS
ARG TARGETARCH
ARG BUILDARCH

ENV CGO_ENABLED=0

WORKDIR /src

# Cache module downloads independently of source edits.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Identity of the build, supplied by the caller (see header). The three -X
# symbols match CPU/Makefile (STR-02).
ARG VERSION=docker
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

# Deterministic static build (-pgo=auto -trimpath -buildvcs=false) with native
# cross-compilation. The --version smoke test runs when target == build arch.
RUN mkdir -p /out \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build \
        -pgo=auto \
        -trimpath \
        -buildvcs=false \
        -ldflags="-s -w -X github.com/agbruneau/Fib/CPU/internal/app.Version=${VERSION} -X github.com/agbruneau/Fib/CPU/internal/app.Commit=${COMMIT} -X github.com/agbruneau/Fib/CPU/internal/app.BuildDate=${BUILD_DATE}" \
        -o /out/fibcalc ./cmd/fibcalc \
    && if [ -z "${TARGETARCH}" ] || [ "${TARGETARCH}" = "${BUILDARCH}" ]; then \
        /out/fibcalc --version; \
    fi


# Multi-arch OCI index digest, tag decorative (same provenance: run 34135480664,
# MediaType `application/vnd.oci.image.index.v1+json` with linux/amd64 and
# linux/arm64/v8). Plain tag digest; explicit nonroot user is set below.
FROM gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84 AS runtime

COPY --from=builder /out/fibcalc /usr/local/bin/fibcalc
# The bigfft-derived code is BSD-3-Clause, whose clause 2 requires its notice to
# travel with any binary distribution; NOTICE carries it in full (EVAL-01).
COPY --from=builder /src/LICENSE /src/NOTICE /usr/share/doc/fibcalc/

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/fibcalc"]
CMD ["--help"]
