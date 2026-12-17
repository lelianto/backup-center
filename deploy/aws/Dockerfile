# DBRaft worker image. Build from the repository root:
#   docker build -f deploy/aws/Dockerfile -t dbraft-worker .
FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
RUN CGO_ENABLED=0 go build -trimpath -o /out/dbraft ./cmd/dbraft

FROM debian:bookworm-slim
# debian:bookworm-slim installs postgresql-client 15. For PostgreSQL 16/17 use
# the PGDG apt repository, and add sqlite3, default-mysql-client/mariadb-client,
# or mongodb-database-tools when running those sources.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates age rclone postgresql-client \
    && rm -rf /var/lib/apt/lists/*
RUN useradd --system --uid 10001 --create-home --home-dir /var/lib/dbraft dbraft \
    && install -d -o dbraft -g dbraft -m 0700 /var/lib/dbraft
COPY --from=build /out/dbraft /usr/local/bin/dbraft
# Inside a container the worker must bind to the container interface. Publish the
# port only on a private network or put a TLS proxy in front of it.
ENV DBRAFT_LISTEN_ADDR=0.0.0.0:8080
USER dbraft
EXPOSE 8080
VOLUME ["/var/lib/dbraft"]
ENTRYPOINT ["/usr/local/bin/dbraft"]
CMD ["serve"]
