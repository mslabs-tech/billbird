# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/billbird ./cmd/billbird \
 && mkdir -p /out/data

# Minimales Image: nur das statische Binary, keine Shell, läuft nicht als root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/billbird /usr/local/bin/billbird
COPY --from=build --chown=nonroot:nonroot /out/data /data
# GOMEMLIMIT: Go gibt Speicher früher frei (Container-Limit 128 MB)
ENV ERP_ADDR=:8080 ERP_DATA_DIR=/data GOMEMLIMIT=64MiB
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/usr/local/bin/billbird", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/billbird"]
CMD ["serve"]
