# syntax=docker/dockerfile:1
# ckiiya-sbc: API, web UI and config generator, as one small static binary.

FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=secret,id=ca,target=/run/secrets/ca,required=false \
    NODE_EXTRA_CA_CERTS=/run/secrets/ca npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS go
WORKDIR /src
COPY control/go.mod control/go.sum ./
# An optional "ca" build secret lets builds work behind a TLS-intercepting proxy.
RUN --mount=type=secret,id=ca,target=/etc/ssl/certs/ca-certificates.crt,required=false go mod download
COPY control/ ./
COPY --from=web /web/dist/ ./internal/webui/dist/
COPY VERSION /VERSION
RUN CGO_ENABLED=0 go build -tags timetzdata -trimpath -ldflags "-s -w -X main.version=$(cat /VERSION)" -o /out/ckiiya-sbc ./cmd/ckiiya-sbc

FROM alpine:3.22
COPY --from=go /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN adduser -D -H -u 10001 sbc \
 && mkdir -p /var/lib/ckiiya-sbc && chown sbc:sbc /var/lib/ckiiya-sbc
COPY --from=go /out/ckiiya-sbc /usr/local/bin/ckiiya-sbc
USER sbc
VOLUME /var/lib/ckiiya-sbc
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ckiiya-sbc"]
