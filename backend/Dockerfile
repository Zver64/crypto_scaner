FROM golang:1.26.12-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/crypto-scanner ./cmd/migrate

# The binaries are built without cgo, so they need no libc.
# Distroless static ships CA certificates and time zone data, runs as a
# non-root user, and has no shell; healthchecks use `crypto-scanner healthcheck`.
FROM gcr.io/distroless/static-debian13:nonroot

COPY --from=build /out/crypto-scanner /usr/local/bin/crypto-scanner
COPY --from=build /out/migrate /usr/local/bin/migrate

EXPOSE 8080

CMD ["/usr/local/bin/crypto-scanner"]
