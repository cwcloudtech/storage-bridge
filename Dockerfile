ARG GOLANG_VERSION=1.26-alpine
ARG ALPINE_VERSION=3.22

FROM golang:${GOLANG_VERSION} AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY main.go VERSION ./
COPY internal ./internal

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/storage-bridge .

FROM build AS unit_tests

CMD ["go", "test", "-v", "./..."]

FROM alpine:${ALPINE_VERSION} AS api

ENV LOG_LEVEL="INFO" \
    LISTEN_ADDR="0.0.0.0" \
    LISTEN_PORT=8080 \
    MANIFEST_FILE_PATH=/app/manifest.json \
    BUCKET_TMP_DIR=/tmp/bucket_files

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata && \
    mkdir -p "${BUCKET_TMP_DIR}"

COPY --from=build /out/storage-bridge /app/storage-bridge
COPY manifest.json /app/

EXPOSE 8080

CMD ["/app/storage-bridge"]
