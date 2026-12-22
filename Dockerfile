# syntax=docker/dockerfile:1
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gopulse ./cmd/gopulse

FROM alpine:3.20
RUN addgroup -S app && adduser -S -G app app \
 && mkdir /data && chown app:app /data
COPY --from=build /out/gopulse /usr/local/bin/gopulse
USER app
ENV HTTP_ADDR=:8080 \
    DB_PATH=/data/gopulse.db \
    WORKER_CONCURRENCY=4 \
    SHUTDOWN_TIMEOUT=30s
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/gopulse"]
