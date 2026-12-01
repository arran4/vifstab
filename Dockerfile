# GoReleaser supplies the already-built executable. This image is a
# disposable demonstration environment, not a host system installation.
FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends nano vim-tiny \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 65532 demo \
    && useradd --uid 65532 --gid 65532 --create-home --shell /bin/bash demo
ARG TARGETOS
ARG TARGETARCH
COPY --chmod=0755 ${TARGETOS}/${TARGETARCH}/vifstab /usr/local/bin/vifstab
COPY LICENSE THIRD_PARTY_NOTICES.txt /usr/share/doc/vifstab/
ENV EDITOR=vi
WORKDIR /home/demo
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/vifstab"]
