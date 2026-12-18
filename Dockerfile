# Not distroless: the Nomad job starts the binary through /bin/sh.
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/alertmatter.bin /app/alertmatter.bin
USER 65534:65534
EXPOSE 7777
ENTRYPOINT ["/app/alertmatter.bin"]
CMD ["--addr=:7777"]
