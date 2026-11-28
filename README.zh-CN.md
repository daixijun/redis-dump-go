[![CI](https://github.com/daixijun/redis-dump-go/actions/workflows/main.yml/badge.svg?branch=master)](https://github.com/daixijun/redis-dump-go/actions/workflows/main.yml)  [![Build status (upstream)](https://github.com/yannh/redis-dump-go/actions/workflows/main.yml/badge.svg?branch=master)](https://github.com/yannh/redis-dump-go/actions/workflows/main.yml)  [![go report card](https://goreportcard.com/badge/github.com/yannh/redis-dump-go)](https://goreportcard.com/report/github.com/yannh/redis-dump-go)

# Redis-dump-go

[English](README.md) | **简体中文**

> **Fork 说明** —— 本仓库是
> [yannh/redis-dump-go](https://github.com/yannh/redis-dump-go) 的 fork，原作者为
> [Yann Hamon](https://github.com/yannh)。原项目、其文档以及下方引用的上游徽章
> 仍作为原创工作的参考。本 fork 在保持行为一致的前提下，改用 Go 1.27 工具链和官方
> [go-redis](https://github.com/redis/go-redis) 客户端。本 fork 的发布产物与镜像见
> [daixijun/redis-dump-go](https://github.com/daixijun/redis-dump-go/releases) 与
> `ghcr.io/daixijun/redis-dump-go`。

将 Redis 中的键导出到文件。设计思路与 https://www.npmjs.com/package/redis-dump 和 https://github.com/delano/redis-dump 类似，但：

* 通过**多个进程与连接**并行导出
* 使用 SCAN 而非 KEYS *，在大数据量下**显著降低内存占用**
* 易于部署与容器化 —— **单二进制**
* 生成 [RESP](https://redis.io/topics/protocol) 文件，而不是 JSON 或命令列表。这种方式**导入更快**，也是 [Redis 官方推荐](https://redis.io/topics/mass-insert)的批量导入方式。

警告：与同类工具一样，Redis-dump-go **不提供**时间点（Point-in-Time）备份能力。请优先使用 [Redis 自身的备份机制](https://redis.io/topics/persistence)。

## 功能特性

* 导出 Redis 服务端的全部数据库，也可只导出单个、多个或一段连续的数据库
* 默认保留键的 TTL
* 支持所有 Redis 类型：string、list、set、zset、hash、stream、vector set、array，以及模块类型（JSON、TimeSeries、Bloom 等）
* 可将导出结果写入文件（`-out`）或输出到 stdout
* 输出格式可配置（Redis 命令、RESP）
* 支持密码认证与 ACL 用户名认证（`-user`）
* 支持 TLS（`-tls`、`-cacert`、`-cert`、`-key`、`-insecure`）

## 支持的数据类型

从 Redis 2.8 到最新版本，所有键类型都可以导出。核心类型使用常规命令回放，因此也能导入到更旧的服务端；
其余类型以字节形式通过 `DUMP` 导出、`RESTORE` 恢复。

| `TYPE` 输出 | 导出方式 |
|---|---|
| `string`（含 bitmap、bitfield、HyperLogLog） | `SET` |
| `list` | `RPUSH` |
| `set` | `SADD` |
| `zset`（含地理索引） | `ZADD` |
| `hash` | `HSET` |
| `stream` | 使用原始 entry ID 的 `XADD` |
| `vectorset`（Redis 8.0+） | `DUMP`/`RESTORE` |
| `array`（Redis 8.8+） | `DUMP`/`RESTORE` |
| 模块类型（`ReJSON-RL`、`TSDB-TYPE`、`MBbloom--`、`MBbloomCF`、`CMSk-TYPE`、`TopK-TYPE`、`TDIS-TYPE` ...） | `DUMP`/`RESTORE` |
| 其他或未来新增类型 | `DUMP`/`RESTORE` |

`DUMP` 载荷带有 RDB 格式版本：只能恢复到版本相同或更新的服务端，模块类型还要求目标端安装了相同模块。
键空间之外的数据（RediSearch 索引定义、stream 消费者组、Lua 脚本 / 函数、ACL、配置）不属于导出的内容。

## 安装

在[发布页面](https://github.com/daixijun/redis-dump-go/releases)下载对应操作系统的版本，
或使用 Docker 镜像：

```bash
$ docker run ghcr.io/daixijun/redis-dump-go:latest -h
Usage of /redis-dump-go:
[...]
```

上游项目也在自己的命名空间下发布了相同的镜像：

```bash
$ docker run ghcr.io/yannh/redis-dump-go:latest -h
```

_镜像仓库_：镜像发布在 GitHub Container Registry。拉取无需认证，公共包
[不产生费用](https://docs.github.com/en/packages/learn-github-packages/about-github-packages#about-billing-for-github-packages)。

## 运行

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
  -version
    	print version and exit

$ redis-dump-go > dump.resp
Database 0: 9 element dumped
Database 1: 1 element dumped

# 或者直接写入文件（同名文件会被覆盖）
$ redis-dump-go -out dump.resp
Database 0: 9 element dumped
Database 1: 1 element dumped

# 只导出部分数据库：单个、列表或区间。
# 不包含键的数据库会被跳过，并在 stderr 输出警告（-s 可关闭）。
$ redis-dump-go -db 2
$ redis-dump-go -db 1,2,5
$ redis-dump-go -db 1-5 -out dump.resp
```

对于启用了密码的 Redis，设置环境变量 REDISDUMPGO\_AUTH：

```
$ export REDISDUMPGO_AUTH=myRedisPassword
$ redis-dump-go
```

## 构建

需要 Go 1.27 或更高版本。

```
$ git clone https://github.com/daixijun/redis-dump-go
$ cd redis-dump-go
$ go test ./...
$ go build
```

或直接安装最新版本：

```
$ go install github.com/daixijun/redis-dump-go@latest
```

## 验证

`make acceptance-tests` 会在 Docker 中运行端到端验收。每个用例都会写入全部核心类型的数据、导出、
清空、用 `redis-cli --pipe` 回放，然后比对 `DEBUG DIGEST`、键数量与剩余 TTL：

| 服务端 | 覆盖范围 |
|---|---|
| Redis 2.8.24 | 从源码构建；覆盖 SCAN 与 `-noscan` |
| Redis 3.0.7、3.2.12、4.0.14 | 覆盖 SCAN 与 `-noscan` |
| Redis 5.0.14 | 覆盖 SCAN 与 `-noscan`，含 stream |
| `redis:alpine`（当前版本） | 100 万键、100 万条 ZSET |

## 导入数据

默认的 `resp` 输出**必须**使用 `redis-cli --pipe` 导入。若不加 `--pipe`，redis-cli 会逐行读取文件，
把 RESP 文本当作内联命令发送，从而报错，例如 `ERR unknown command '$6'` 或
`ERR wrong number of arguments for 'hset' command`：

```
$ redis-cli --pipe < redis-backup.txt
All data transferred. Waiting for the last reply...
Last reply received from server.
errors: 0, replies: 9
```

`commands` 输出（每行一条 Redis 命令）可以不加 `--pipe` 直接导入：

```
$ redis-dump-go -output commands -out dump.cmd
$ redis-cli < dump.cmd
```

## 发布说明与注意事项

 * 默认不会在写入前做清理。导入时，hash、set 和队列会与 Redis 中已存在的数据合并；通过 `DUMP`/`RESTORE` 恢复的键会被覆盖（`RESTORE ... REPLACE`）。
 * stream 使用保留原始 entry ID 的 `XADD` 恢复。消费者组、消费者与待处理消息**不会**被导出，最后生成的 ID 不会保留，条目已清空的 stream 也不会被重建。
 * hash 字段级 TTL（Redis 7.4+）不会被保留。
 * hash 字段按排序后的顺序写出，因此同一份数据多次导出结果完全一致。