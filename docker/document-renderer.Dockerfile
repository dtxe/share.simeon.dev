FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/document-renderer ./cmd/document-renderer

# Poppler is supplied by the maintained Alpine security repository. Rebuild
# regularly to receive parser security fixes (do not freeze an old PDF parser).
FROM alpine:3.22
# Standard PDF fonts are often referenced rather than embedded in receipts.
# Install metric-compatible fonts/cache at build time for the read-only runtime.
RUN apk add --no-cache poppler-utils font-liberation \
    && fc-cache -f \
    && addgroup -S -g 10001 renderer \
    && adduser -S -D -H -u 10001 -G renderer renderer
COPY --from=build /out/document-renderer /document-renderer
USER 10001:10001
WORKDIR /tmp
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --retries=10 CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/document-renderer"]
