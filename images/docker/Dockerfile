FROM docker:29.10.2-dind@sha256:ea4198646b458d9ba65d6d44df09d10552b16f0daf72d19444efbaa0f1c5728e
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
      org.opencontainers.image.licenses=Apache-2.0
RUN apk add --no-cache e2fsprogs blkid
COPY --chmod=0755 images/docker/start.sh /usr/local/bin/hatch-docker-start
ENTRYPOINT ["/usr/local/bin/hatch-docker-start"]
