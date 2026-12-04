# OpenSIPS 3.6 from the official OpenSIPS "SBC community edition" image,
# which ships the TLS, auth and uac modules Ckiiya SBC needs.
FROM opensips/opensips:sbc-ce@sha256:122fc2b3939da0429fbd883094fcc566c3bff692e3bc301fa2d1918422c4750c
COPY supervise.sh /usr/local/bin/supervise.sh
ENTRYPOINT ["/usr/local/bin/supervise.sh"]
