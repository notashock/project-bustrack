FROM golang:1-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go blocklist.txt config.default.json ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /busapi . \
 && mkdir -p /out/data/bundles /out/data/chat

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /busapi /busapi
# Pre-owned dir so the named volume is writable by the nonroot user.
COPY --from=build --chown=65532:65532 /out/data /data
EXPOSE 8080
ENTRYPOINT ["/busapi"]
