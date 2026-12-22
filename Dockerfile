FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/edgegate ./cmd/edgegate

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/edgegate /usr/local/bin/edgegate
COPY config.example.json /etc/edgegate/config.json
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/edgegate", "-config", "/etc/edgegate/config.json"]
