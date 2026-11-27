[![CI](https://github.com/daixijun/redis-dump-go/actions/workflows/main.yml/badge.svg?branch=master)](https://github.com/daixijun/redis-dump-go/actions/workflows/main.yml)  [![Build status (upstream)](https://github.com/yannh/redis-dump-go/workflows/build/badge.svg?branch=master)](https://github.com/yannh/redis-dump-go/actions?query=branch%3Amaster)  [![go report card](https://goreportcard.com/badge/github.com/yannh/redis-dump-go)](https://goreportcard.com/report/github.com/yannh/redis-dump-go)

# Redis-dump-go

**English** | [简体中文](README.zh-CN.md)

> **Fork notice** — this repository is a fork of
> [yannh/redis-dump-go](https://github.com/yannh/redis-dump-go), originally
> written by [Yann Hamon](https://github.com/yannh). The original project, its
> documentation and the upstream badge below remain the reference for the
> original work. This fork tracks it with a Go 1.27 toolchain and the official
> [go-redis](https://github.com/redis/go-redis) client. Fork releases and
> images are published at
> [daixijun/redis-dump-go](https://github.com/daixijun/redis-dump-go/releases)
> and `ghcr.io/daixijun/redis-dump-go`.

Dump Redis keys to a file. Similar in spirit to https://www.npmjs.com/package/redis-dump and https://github.com/delano/redis-dump but:

* Will dump keys across **several processes & connections**
* Uses SCAN rather than KEYS * for much **reduced memory footprint** with large databases
* Easy to deploy & containerize - **single binary**.
* Generates a [RESP](https://redis.io/topics/protocol) file rather than a JSON or a list of commands. This is **faster to ingest**, and [recommended by Redis](https://redis.io/topics/mass-insert) for mass-inserts.

Warning: like similar tools, Redis-dump-go does NOT provide Point-in-Time backups. Please use [Redis backups methods](https://redis.io/topics/persistence) when possible.

## Features

* Dumps all databases present on the Redis server, or a single DB, a list or a range of them
* Keys TTL are preserved by default
* Supports all Redis types: strings, lists, sets, sorted sets, hashes, streams, vector sets, arrays and module types (JSON, TimeSeries, Bloom, ...)
* Can write the dump to a file (`-out`) or to stdout
* Configurable Output (Redis commands, RESP)
* Redis password and ACL (`-user`) authentication
* TLS (`-tls`, `-cacert`, `-cert`, `-key`, `-insecure`)

## Supported data types

Every key type can be dumped, from Redis 2.8 up to the latest version. Core types are replayed with
regular commands, so they can be imported into older servers as well. Everything else is dumped
byte-for-byte with `DUMP` and restored with `RESTORE`.

| `TYPE` output | Dumped with |
|---|---|
| `string` (including bitmaps, bitfields and HyperLogLog) | `SET` |
| `list` | `RPUSH` |
| `set` | `SADD` |
| `zset` (including geospatial indexes) | `ZADD` |
| `hash` | `HSET` |
| `stream` | `XADD` with the original entry IDs |
| `vectorset` (Redis 8.0+) | `DUMP`/`RESTORE` |
| `array` (Redis 8.8+) | `DUMP`/`RESTORE` |
| module types (`ReJSON-RL`, `TSDB-TYPE`, `MBbloom--`, `MBbloomCF`, `CMSk-TYPE`, `TopK-TYPE`, `TDIS-TYPE`, ...) | `DUMP`/`RESTORE` |
| any other or future type | `DUMP`/`RESTORE` |

`DUMP` payloads carry an RDB format version: they can only be restored into a server whose version is
the same or newer than the one they were produced on, and module types require the same module to be
installed on the target. Data that lives outside the keyspace (RediSearch index definitions, stream
consumer groups, Lua scripts / functions, ACLs, configuration) is not part of a dump.

## Installation

Download the appropriate version for your operating system on [the release page](https://github.com/daixijun/redis-dump-go/releases),
or use the Docker image:

```bash
$ docker run ghcr.io/daixijun/redis-dump-go:latest -h
Usage of /redis-dump-go:
[...]
```

The upstream project publishes the same images under its own namespace:

```bash
$ docker run ghcr.io/yannh/redis-dump-go:latest -h
```

_Bandwidth costs_: Redis-dump-go is hosted on Github Container Registry which is currently in Beta. During that period,
[bandwidth is free](https://docs.github.com/en/packages/guides/about-github-container-registry). After that period,
a Github Account might be required / bandwidth costs might be applicable.

## Run

```
$ redis-dump-go -h
Usage: redis-dump-go [OPTION]...
  -batchSize int
    	HSET/RPUSH/SADD/ZADD only add 'batchSize' items at a time (default 1000)
  -cacert string
    	CA Certificate file to verify with
  -cert string
    	Private key file to authenticate with
  -db string
    	Databases to dump - a single DB (2), a list (1,2,5) or a range (1-5). Only databases containing keys are dumped. Default: all databases
  -filter string
    	Key filter to use (default "*")
  -h	show help information
  -host string
    	Server host (default "127.0.0.1")
  -insecure
    	Allow insecure TLS connection by skipping cert validation
  -key string
    	SSL private key file path
  -n int
    	Parallel workers (default 10)
  -noscan
    	Use KEYS * instead of SCAN - for Redis <=2.8
  -out string
    	Output file to write the dump to (default: stdout)
  -output string
    	Output type - can be resp or commands (default "resp")
  -port int
    	Server port (default 6379)
  -s	Silent mode (disable logging of progress / stats)
  -tls
    	Establish a secure TLS connection
  -ttl
    	Preserve Keys TTL (default true)
  -user string
    	Username

$ redis-dump-go > dump.resp
Database 0: 9 element dumped
Database 1: 1 element dumped

# Or write directly to a file (existing files are overwritten)
$ redis-dump-go -out dump.resp
Database 0: 9 element dumped
Database 1: 1 element dumped

# Only dump some databases: a single one, a list or a range.
# Databases without keys are skipped, with a warning on stderr (hidden by -s).
$ redis-dump-go -db 2
$ redis-dump-go -db 1,2,5
$ redis-dump-go -db 1-5 -out dump.resp
```

For password-protected Redis servers, set the shell variable REDISDUMPGO\_AUTH:

```
$ export REDISDUMPGO_AUTH=myRedisPassword
$ redis-dump-go
```

## Build

Go 1.27 or later is required.

```
$ git clone https://github.com/daixijun/redis-dump-go
$ cd redis-dump-go
$ go test ./...
$ go build
```

Or install the latest release directly:

```
$ go install github.com/daixijun/redis-dump-go@latest
```

## Verification

`make acceptance-tests` runs the end-to-end suite in Docker. Every case seeds all core types, dumps,
flushes, restores with `redis-cli --pipe`, then compares `DEBUG DIGEST`, the key count and the
remaining TTL:

| Server | Coverage |
|---|---|
| Redis 2.8.24 | built from source; SCAN and `-noscan` |
| Redis 3.0.7, 3.2.12, 4.0.14 | SCAN and `-noscan` |
| Redis 5.0.14 | SCAN and `-noscan`, including streams |
| `redis:alpine` (current) | 1M keys and a 1M-entry ZSET |

## Importing the data

The default `resp` output **must** be imported with `redis-cli --pipe`. Without `--pipe`, redis-cli reads the file
line by line and sends the RESP protocol text as inline commands, which fails with errors such as
`ERR unknown command '$6'` or `ERR wrong number of arguments for 'hset' command`:

```
$ redis-cli --pipe < redis-backup.txt
All data transferred. Waiting for the last reply...
Last reply received from server.
errors: 0, replies: 9
```

The `commands` output (one Redis command per line) can be imported without `--pipe`:

```
$ redis-dump-go -output commands -out dump.cmd
$ redis-cli < dump.cmd
```

## Release Notes & Gotchas

 * By default, no cleanup is performed before inserting data. When importing the resulting file, hashes, sets and queues will be merged with data already present in the Redis. Keys restored with `DUMP`/`RESTORE` are overwritten (`RESTORE ... REPLACE`).
 * Streams are restored with `XADD` commands that preserve the original entry IDs. Consumer groups, consumers and pending messages are **not** dumped, the last generated ID is not preserved, and streams with no entries left are not recreated.
 * Hash field TTLs (Redis 7.4+) are not preserved.
 * Hash fields are written in sorted order, so dumping the same data twice produces identical output.