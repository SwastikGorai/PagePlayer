FROM dxflrs/garage:v2.5.0@sha256:677e5b758e4425a325b811c425c026bf35a4bf42f7ddbaa773de3f4fd779a5a5 AS garage

FROM alpine:3.22@sha256:2e0b81d60597f449baa56dc25d355367869d2dca4cd57e866f1e2b52af3eb55f
COPY --from=garage /garage /usr/local/bin/garage
COPY config.sh init.sh /usr/local/bin/
RUN chmod 0755 /usr/local/bin/config.sh /usr/local/bin/init.sh
