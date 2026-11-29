# Independent qualification artifact. No app server, root entrypoint, SSH or
# Docker daemon is started. The base is the previously certified runtime image.
FROM 10.78.0.1:15533/ciatto/openmausbot@sha256:2dd60b66676ae63edf4a3a1583289818da29be641e995fbe417d8798d6b41b52
USER root
RUN apt-get update \
 && apt-get install -y --no-install-recommends tigervnc-standalone-server=1.15.0+dfsg-2build1 xauth=1:1.1.2-1.1build1 x11-utils=7.7+7build1 \
 && rm -rf /var/lib/apt/lists/* \
 && test -x /usr/bin/Xvnc && test -x /usr/bin/xdpyinfo
COPY --chown=0:0 probe.cjs /opt/ciatto-desktop/probe.cjs
USER 1001:1001
HEALTHCHECK NONE
ENTRYPOINT []
# A canary must explicitly select the reviewed test command. Never accidentally
# start the inherited application or an unauthenticated desktop server.
CMD ["/bin/false"]
