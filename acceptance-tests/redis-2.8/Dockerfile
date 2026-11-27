# The official redis:2.8 image can no longer be pulled (its base layer was
# removed from Docker Hub), so build 2.8 from source instead. This also keeps
# the acceptance suite runnable on the host architecture.
FROM debian:bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends build-essential wget ca-certificates \
 && wget -q https://download.redis.io/releases/redis-2.8.24.tar.gz \
 && tar xzf redis-2.8.24.tar.gz \
 && cd redis-2.8.24 \
 && make MALLOC=libc -j"$(nproc)" \
 && strip src/redis-server \
 && cp src/redis-server /usr/local/bin/redis-server \
 && cd / \
 && rm -rf /redis-2.8.24* /var/lib/apt/lists/*

EXPOSE 6379
ENTRYPOINT ["redis-server"]