#!/bin/sh -e

echo "-> Installing Redis-cli and Bats"
apk add redis bats ncurses

echo "-> Waiting for Redis to start..."
timeout 30 sh -c 'until redis-cli -h redis -p 6379 PING >/dev/null; do sleep 1; done'

# Older servers used by the compatibility tests. Redis 2.8 is built from
# source on first run, so allow a little more time for it.
for host in redis28 redis30 redis32 redis40 redis50; do
	echo "-> Waiting for ${host}..."
	timeout 90 sh -c "until redis-cli -h ${host} -p 6379 PING >/dev/null 2>&1; do sleep 1; done"
done

echo "-> Running acceptance tests..."
bats --tap acceptance.bats --verbose-run