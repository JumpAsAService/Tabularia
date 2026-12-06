# The stream consumers' pods (docs/specs/stream-service.md, «Piece 2»): a Go program without
# cgo that reads a topic into batches of Parquet. Built from the repository root's gateway-go/
# (the program takes the gateway's internal/kafkaconn, and what it needs, through its go.mod's
# replace):
#   docker build -t tabularia-stream:dev -f gateway-go/stream/Dockerfile gateway-go
FROM golang:1.27.3-bookworm AS build
# the release's version (the release workflow gives it), printed by `/stream version`
ARG VERSION=dev
ENV CGO_ENABLED=0
WORKDIR /src
COPY go.mod go.sum ./
COPY internal/kafkaconn internal/kafkaconn
COPY internal/dbtls internal/dbtls
COPY internal/egress internal/egress
COPY internal/pyjson internal/pyjson
COPY internal/pystr internal/pystr
COPY dataapi/licences.sh /licences.sh
COPY stream stream
WORKDIR /src/stream
# then the licences of every module it links, checked against licences.json (the data APIs' script)
RUN go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/stream . \
 && sh /licences.sh /out/licenses

FROM debian:bookworm-slim
# the CA certificates, for the brokers over TLS and the storage's links
RUN set -e; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates; \
    rm -rf /var/lib/apt/lists/*; \
    groupadd --system --gid 10001 app; \
    useradd --system --uid 10001 --gid app --no-create-home --shell /usr/sbin/nologin app; \
    mkdir -p /data && chown 10001:10001 /data && chmod 700 /data
COPY --from=build /out/stream /stream
COPY --from=build /out/licenses /usr/share/licenses/tabularia-stream
USER 10001:10001
# the only place it writes: an emptyDir in the pod (the root filesystem read-only)
VOLUME /data
ENV STREAM__DATA_DIR=/data
ENTRYPOINT ["/stream"]
