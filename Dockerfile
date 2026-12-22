# syntax=docker/dockerfile:1

# ---- Build: binário estático, sem CGO ----
FROM golang:1.22-alpine AS build
WORKDIR /src

# Dependências primeiro: esta camada fica em cache enquanto go.mod/go.sum não mudarem.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/netprobe ./cmd/netprobe \
 && mkdir -p /out/data

# ---- Runtime: sem shell, usuário não-root ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/netprobe /usr/local/bin/netprobe
# /data pertence ao usuário nonroot (uid 65532) para o volume poder gravar o SQLite.
COPY --from=build --chown=65532:65532 /out/data /data
WORKDIR /data
VOLUME ["/data"]

ENTRYPOINT ["/usr/local/bin/netprobe"]
CMD ["--help"]
