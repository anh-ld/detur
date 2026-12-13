FROM litestream/litestream:0.3.13 AS litestream

FROM ghcr.io/anh-ld/detur:0.22.1
USER root
COPY --from=litestream /usr/local/bin/litestream /usr/local/bin/litestream
COPY --chown=detur:detur litestream.yml /etc/litestream.yml
COPY --chown=detur:detur entrypoint.sh /app/entrypoint.sh
RUN chmod +x /app/entrypoint.sh
USER detur
EXPOSE 8080 8081
ENTRYPOINT ["/app/entrypoint.sh"]
