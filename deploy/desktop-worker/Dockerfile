# Independent AMD64 desktop qualification artifact. No private registry source
# access, control-plane application, credentials, CLI engines or Docker client.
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
RUN test "$(stat -c %a /opt/ciatto-desktop)" = 755 && test "$(stat -c %a /opt/ciatto-desktop/probe.cjs)" = 444
ENV HOME=/data
USER 1001:1001
HEALTHCHECK NONE
ENTRYPOINT []
# The canary must select the reviewed probe. No unauthenticated server starts.
CMD ["/bin/false"]
