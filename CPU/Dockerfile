# FibCalc reproducible multi-arch container build image.

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81 AS builder

ARG TARGETOS
ARG TARGETARCH
ARG BUILDARCH

ENV CGO_ENABLED=0

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=docker
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

RUN mkdir -p /out \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build \
        -pgo=auto \
        -trimpath \
        -buildvcs=false \
        -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildDate=${BUILD_DATE}" \
        -o /out/fibcalc ./cmd/fibcalc \
    && if [ -z "${TARGETARCH}" ] || [ "${TARGETARCH}" = "${BUILDARCH}" ]; then \
        /out/fibcalc --version; \
    fi

FROM gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84 AS runtime

COPY --from=builder /out/fibcalc /usr/local/bin/fibcalc
COPY --from=builder /src/LICENSE /src/NOTICE /usr/share/doc/fibcalc/

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/fibcalc"]
CMD ["--help"]
