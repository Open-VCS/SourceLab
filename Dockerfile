# Packages pre-built binary and frontend assets into a minimal image.
FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates && \
    rm -rf /var/lib/apt/lists/*
COPY sourcelab /usr/local/bin/sourcelab
COPY web /opt/sourcelab/web
ENV SOURCELAB_STATIC_ASSETS_PATH=/opt/sourcelab/web
WORKDIR /opt/sourcelab
EXPOSE 8080
EXPOSE 41337
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD ["sourcelab", "healthcheck"]
CMD ["sourcelab", "serve"]
