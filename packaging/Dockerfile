# syntax=docker/dockerfile:1
# Builds the Ckiiya SBC Debian packages and the slim container images.
#
#   docker buildx build -f packaging/Dockerfile --target debs --output type=local,dest=dist/debs .
#   docker buildx build -f packaging/Dockerfile --target rtpengine-runtime -t ckiiya/sbc-rtpengine .
#
# An optional "ca" build secret lets builds work behind a TLS-intercepting proxy.

ARG DEBIAN=debian:bookworm

# ---- voice-only FFmpeg ----
FROM ${DEBIAN} AS ffmpeg
RUN apt-get update && apt-get install -y --no-install-recommends \
      build-essential pkg-config nasm curl ca-certificates xz-utils \
      libopus-dev libspeex-dev libgsm1-dev libopencore-amrnb-dev libopencore-amrwb-dev \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src/packaging
COPY packaging/versions.env packaging/*.sh ./
RUN --mount=type=secret,id=ca,target=/etc/ssl/certs/ca-certificates.crt,required=false ./build-ffmpeg.sh

# ---- rtpengine ----
FROM ffmpeg AS rtpengine
RUN apt-get update && apt-get install -y --no-install-recommends \
      gperf pandoc libglib2.0-dev libjson-glib-dev libssl-dev libpcre2-dev libpcre3-dev \
      libxmlrpc-core-c3-dev libhiredis-dev libcurl4-openssl-dev libevent-dev libpcap0.8-dev \
      libspandsp-dev libwebsockets-dev libbcg729-dev libiptc-dev libxtables-dev libmnl-dev \
      libnftnl-dev libjwt-dev libsystemd-dev libmariadb-dev-compat zlib1g-dev \
 && rm -rf /var/lib/apt/lists/*
RUN --mount=type=secret,id=ca,target=/etc/ssl/certs/ca-certificates.crt,required=false ./build-rtpengine.sh

# ---- OpenSIPS, from the official OpenSIPS repository ----
FROM ${DEBIAN} AS opensips
RUN apt-get update && apt-get install -y --no-install-recommends curl ca-certificates && rm -rf /var/lib/apt/lists/*
COPY packaging/versions.env /tmp/
RUN --mount=type=secret,id=ca,target=/etc/ssl/certs/ca-certificates.crt,required=false \
    . /tmp/versions.env \
 && curl -fsSL https://apt.opensips.org/opensips-org.gpg -o /usr/share/keyrings/opensips.gpg \
 && echo "deb [signed-by=/usr/share/keyrings/opensips.gpg] https://apt.opensips.org bookworm ${OPENSIPS_SERIES}-releases" > /etc/apt/sources.list.d/opensips.list \
 && apt-get update \
 && mkdir -p /out && cd /out \
 && apt-get download opensips opensips-auth-modules opensips-tls-module opensips-tls-openssl-module opensips-tlsmgm-module \
 && ls -l /out
# The opensips package depends on Python only for optional helper scripts
# (the SBC never runs them). Drop that dependency so the appliance does not
# carry a Python runtime; the scripts stay in the package.
RUN cd /out && f=$(ls opensips_*.deb) && mkdir x && dpkg-deb -R "$f" x \
 && echo "python scripts in opensips:" && (grep -rlI '^#!.*python' x || true) \
 && sed -i -E '/^Depends:/ s/,? *python[^,]*\| *python-is-python3//; /^Depends:/ s/^Depends: *, */Depends: /' x/DEBIAN/control \
 && grep '^Depends:' x/DEBIAN/control && ! grep -q '^Depends:.*python' x/DEBIAN/control \
 && dpkg-deb -Zxz -b x "$f" >/dev/null && rm -rf x && ls -l /out

# ---- the control service ----
FROM node:22-bookworm-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=secret,id=ca,target=/run/secrets/ca,required=false \
    NODE_EXTRA_CA_CERTS=/run/secrets/ca npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-bookworm AS control
WORKDIR /src
COPY control/go.mod control/go.sum ./
RUN --mount=type=secret,id=ca,target=/etc/ssl/certs/ca-certificates.crt,required=false go mod download
COPY control/ ./
COPY --from=web /web/dist/ ./internal/webui/dist/
COPY VERSION /VERSION
RUN CGO_ENABLED=0 go build -tags timetzdata -trimpath -ldflags "-s -w -X main.version=$(cat /VERSION)" -o /out/ckiiya-sbc ./cmd/ckiiya-sbc

FROM ${DEBIAN} AS sbc-deb
WORKDIR /src/packaging
COPY packaging/mkdeb.sh ./
COPY packaging/ckiiya-sbc/ /stage/ckiiya-sbc/
COPY packaging/update-keys/ /tmp/keys/
COPY VERSION /VERSION
COPY --from=control /out/ckiiya-sbc /stage/ckiiya-sbc/usr/bin/ckiiya-sbc
COPY --from=rtpengine /out/ /tmp/debs/
COPY --from=opensips /out/ /tmp/debs/
RUN mkdir -p /stage/ckiiya-sbc/usr/share/ckiiya-sbc/update-keys && find /tmp/keys -name '*.pub' -exec cp {} /stage/ckiiya-sbc/usr/share/ckiiya-sbc/update-keys/ \; ; \
    rtp=$(dpkg-deb -f /tmp/debs/ckiiya-rtpengine_*.deb Version) \
 && osv=$(dpkg-deb -f "$(ls /tmp/debs/opensips_*.deb)" Version) \
 && ./mkdeb.sh /stage/ckiiya-sbc ckiiya-sbc "$(cat /VERSION)" /out \
      "ckiiya-rtpengine (= $rtp), opensips (= $osv), opensips-auth-modules (= $osv), opensips-tls-module (= $osv), opensips-tls-openssl-module (= $osv), opensips-tlsmgm-module (= $osv), adduser, apt, ca-certificates" \
      "Ckiiya SBC session border controller\n Web UI, API and configuration generator for an SBC built from OpenSIPS and\n rtpengine, with dashboards, call records, SIP traces and signed updates."

# ---- all packages, for the appliance image and update bundles ----
FROM scratch AS debs
COPY --from=rtpengine /out/ /
COPY --from=opensips /out/ /
COPY --from=sbc-deb /out/ /

# ---- slim runtime images for the Docker Compose stack ----
FROM ${DEBIAN}-slim AS rtpengine-runtime
COPY --from=rtpengine /out/ /tmp/debs/
RUN apt-get update && apt-get install -y --no-install-recommends /tmp/debs/*.deb \
 && rm -rf /tmp/debs /var/lib/apt/lists/* && rtpengine --version
COPY packaging/ckiiya-sbc/usr/lib/ckiiya-sbc/supervise-rtpengine.sh /usr/local/bin/supervise.sh
ENTRYPOINT ["/usr/local/bin/supervise.sh"]

FROM ${DEBIAN}-slim AS opensips-runtime
COPY --from=opensips /out/ /tmp/debs/
RUN apt-get update && apt-get install -y --no-install-recommends procps /tmp/debs/*.deb \
 && rm -rf /tmp/debs /var/lib/apt/lists/* && opensips -V | head -1
COPY packaging/ckiiya-sbc/usr/lib/ckiiya-sbc/supervise-opensips.sh /usr/local/bin/supervise.sh
ENTRYPOINT ["/usr/local/bin/supervise.sh"]
