# syntax=docker/dockerfile:1
# SPDX-License-Identifier: MIT
#
# Container image of ethernetipctl, for tests of EtherNet/IP and Logix clients.
#
#   docker build -f packaging/Dockerfile -t ethernetipctl .
#   docker run --rm -v "$PWD:/work:ro" ethernetipctl adapter --project line.L5X --allow-any-client --check
#
# See docs/adapter-config.md, "In a container".

# Runs on the architecture of the build machine and cross-compiles: the tool is pure Go.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /src
COPY . .
ARG VERSION=dev TAG= COMMIT= BUILD_DATE=
ARG TARGETOS TARGETARCH
RUN set -eu; \
    export CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly; \
    go mod download && go mod verify; \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
        -ldflags "-s -w -X main.version=${VERSION} -X main.tag=${TAG} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
        -o /out/ethernetipctl .; \
    mkdir -p /out/licenses/go /out/work; \
    cp LICENSE /out/licenses/LICENSE; \
    cp "$(go env GOROOT)/LICENSE" /out/licenses/go/LICENSE; \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u | \
    while read -r module dir; do \
        [ -n "$module" ] || continue; \
        mkdir -p "/out/licenses/$module"; \
        find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'NOTICE*' -o -iname 'COPYING*' \) -exec cp {} "/out/licenses/$module/" \; ; \
        test -n "$(ls "/out/licenses/$module")" || { echo "no licence text of $module" >&2; exit 1; }; \
    done

# No shell, no libc, no package manager: the static binary, licences and a user.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.title="ethernetipctl" \
      org.opencontainers.image.description="OT Fabric command line tool for EtherNet/IP and CIP, with a simulated adapter and a simulated Logix controller" \
      org.opencontainers.image.source="https://github.com/otfabric/ethernetipctl" \
      org.opencontainers.image.licenses="MIT"
COPY --from=build /out/ethernetipctl /usr/local/bin/ethernetipctl
COPY --from=build /out/licenses /licenses
COPY --from=build /out/work /work
WORKDIR /work
EXPOSE 44818/tcp 44818/udp 2222/udp
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/ethernetipctl"]
