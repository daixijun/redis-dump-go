FROM alpine:3.24 AS certs
RUN apk add ca-certificates

FROM scratch AS redis-dump-go
ARG TARGETPLATFORM
LABEL maintainer="Yann HAMON <yann@mandragor.org>"
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY ${TARGETPLATFORM}/redis-dump-go /redis-dump-go
ENTRYPOINT ["/redis-dump-go"]
