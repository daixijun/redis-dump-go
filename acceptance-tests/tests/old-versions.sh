#!/bin/sh -e

# Verifies that a dump produced from an old Redis instance can be restored
# verbatim into that same instance.
#
# Usage: old-versions.sh <host> <port> [stream]
#   stream: 1 when the server supports streams (Redis >= 5.0)

HOST=$1
PORT=$2
STREAM=${3:-0}
BIN=${REDIS_DUMP_BIN:-/redis-dump-go}

C="redis-cli -h ${HOST} -p ${PORT}"

# Fill every core type, including values that exercise the serializers:
# spaces, unicode, binary bytes and a key name with a space.
seed() {
	$C flushall >/dev/null
	$C set s1 "hello world" >/dev/null
	$C set s2 "😈 unicode" >/dev/null
	$C set "key with space" v1 >/dev/null
	printf '\141\000\001\177\377\142' | $C -x set bin1 >/dev/null
	$C rpush l1 a b c d e >/dev/null
	$C sadd st1 m1 m2 m3 >/dev/null
	$C hset h1 f1 v1 f2 v2 f3 "with space" >/dev/null
	$C zadd z1 1 alpha 2 beta 3.5 gamma >/dev/null
	$C set exp1 ttl EX 100 >/dev/null
	if [ "$STREAM" = "1" ]; then
		$C xadd x1 1-1 field1 value1 field2 value2 >/dev/null
		$C xadd x1 2-2 field3 value3 >/dev/null
	fi
}

restore_and_compare() {
	extra_args=$1

	before=$($C debug digest)
	before_size=$($C dbsize)
	before_ttl=$($C ttl exp1)

	$BIN -host "$HOST" -port "$PORT" -output resp $extra_args > backup

	$C flushall >/dev/null
	if ! $C --pipe < backup > pipe.log 2>&1; then
		echo "ERROR - redis-cli --pipe failed"
		cat pipe.log
		exit 1
	fi
	if ! grep -q "errors: 0" pipe.log; then
		echo "ERROR - restore reported errors:"
		cat pipe.log
		exit 1
	fi

	after=$($C debug digest)
	after_size=$($C dbsize)
	after_ttl=$($C ttl exp1)

	if [ "${before_size:-0}" -eq 0 ]; then
		echo "ERROR - nothing was dumped"
		exit 1
	fi
	if [ "$before_size" != "$after_size" ]; then
		echo "ERROR - restored ${after_size} keys, expected ${before_size}"
		exit 1
	fi
	if [ "$before" != "$after" ]; then
		echo "ERROR - dataset digest changed: ${before} -> ${after}"
		exit 1
	fi

	# DEBUG DIGEST does not cover expirations on these servers, so check the
	# TTL explicitly. EXPIREAT keeps the absolute deadline, so the remaining
	# TTL must stay within a few seconds of the original.
	if [ "${before_ttl:-0}" -le 0 ]; then
		echo "ERROR - exp1 has no TTL before dumping (${before_ttl})"
		exit 1
	fi
	if [ "${after_ttl:-0}" -le 0 ] || [ $((before_ttl - after_ttl)) -gt 10 ]; then
		echo "ERROR - TTL not preserved: ${before_ttl} -> ${after_ttl}"
		exit 1
	fi

	echo "OK - ${after_size} keys, digest ${after} matches, TTL ${before_ttl} -> ${after_ttl}"
}

echo "-> Dumping/restoring with SCAN on ${HOST}:${PORT}"
seed
restore_and_compare ""

echo "-> Dumping/restoring with KEYS (-noscan) on ${HOST}:${PORT}"
seed
restore_and_compare "-noscan"

rm -f backup pipe.log
exit 0