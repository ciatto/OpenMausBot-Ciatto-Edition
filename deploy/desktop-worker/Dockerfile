# Independent AMD64 desktop qualification artifact. No private registry source
# access, control-plane application, credentials, CLI engines or Docker client.
FROM golang:1.27.4@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666 AS lifecycle-build
ENV GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=off GOSUMDB=off
WORKDIR /src
COPY --chmod=0444 worker/go.mod worker/main.go worker/main_test.go ./
RUN --network=none go test -count=1 ./... \
 && go build -trimpath -buildvcs=false -ldflags="-s -w" -o /desktop-worker .
FROM node:24-trixie-slim@sha256:4d00acb4bcc42c454c4eb801526f7ad7f772ea3bd4fd168c5cc2e384abcbb9d4 AS node-runtime
FROM ubuntu:26.04@sha256:d66b366dac61b575bee2aef07e9c26e8070096fbe84a3d4d3eb0da069b5d76db
COPY --from=node-runtime /usr/local/bin/node /usr/local/bin/node
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get upgrade -y \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates libstdc++6 libgcc-s1 libatomic1 tigervnc-standalone-server=1.15.0+dfsg-2build1 xauth=1:1.1.2-1.1build1 x11-utils=7.7+7build1 fonts-freefont-ttf \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 1001 desktop \
 && useradd -u 1001 -g 1001 --create-home desktop \
 && install -d -o 1001 -g 1001 -m 0700 /data \
 && node --version && test -x /usr/bin/Xvnc && test -x /usr/bin/xdpyinfo && test -x /usr/bin/xmessage
# Source checkout permissions may be restricted by the build runner umask.
RUN install -d -o 0 -g 0 -m 0755 /opt/ciatto-desktop
COPY --chown=0:0 --chmod=0444 probe.cjs /opt/ciatto-desktop/probe.cjs
COPY --from=lifecycle-build --chown=0:0 --chmod=0555 /desktop-worker /opt/ciatto-desktop/worker
# Keep one validation layer: the consumer contract rejects duplicate layer digests.
RUN test "$(stat -c %a /opt/ciatto-desktop)" = 755 && test "$(stat -c %a /opt/ciatto-desktop/worker)" = 555 \
 && test "$(stat -c %a /opt/ciatto-desktop/probe.cjs)" = 444
ENV HOME=/data
USER 1001:1001
HEALTHCHECK NONE
ENTRYPOINT []
# The canary must select the reviewed probe. No unauthenticated server starts.
CMD ["/bin/false"]
