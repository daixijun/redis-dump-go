#!/usr/bin/env bats

@test "Prints help on -h" {
  run /redis-dump-go -h
  [ "${lines[0]}" == 'Usage: /redis-dump-go [OPTION]...' ]
  [ "$status" -eq 0 ]
}

@test "fail on incorrect parameters" {
  run /redis-dump-go -fail
  [ "$status" -eq 1 ]
}

@test "Prints the version on -version" {
  run /redis-dump-go -version
  [ "$status" -eq 0 ]
  [ -n "${lines[0]}" ]
}

@test "Pass when using a non-default db" {
  run tests/select-db.sh
  [ "$status" -eq 0 ]
}

@test "Pass when using a non-default db, and a password" {
  run tests/select-db-with-password.sh
  [ "$status" -eq 0 ]
}

@test "Pass when using a non-default db, and a password with username" {
  run tests/select-db-with-username-password.sh
  [ "$status" -eq 0 ]
}

@test "Dumping / restoring all databases" {
  run tests/multiple-dbs.sh
  [ "$status" -eq 0 ]
}

# https://github.com/yannh/redis-dump-go/issues/11
# https://github.com/yannh/redis-dump-go/issues/18
@test "Pass when importing a ZSET with 1M entries" {
  run tests/large-zset.sh
  [ "$status" -eq 0 ]
}

@test "Pass when importing 1M key/values" {
  run tests/1mkeys.sh
  [ "$status" -eq 0 ]
}

# Old servers predate HELLO, ACL and the RESP3 handshake, so these tests guard
# the client compatibility path. Streams only exist from Redis 5.0.
@test "Dumps and restores Redis 2.8" {
  run tests/old-versions.sh redis28 6379 0
  [ "$status" -eq 0 ]
}

@test "Dumps and restores Redis 3.0" {
  run tests/old-versions.sh redis30 6379 0
  [ "$status" -eq 0 ]
}

@test "Dumps and restores Redis 3.2" {
  run tests/old-versions.sh redis32 6379 0
  [ "$status" -eq 0 ]
}

@test "Dumps and restores Redis 4.0" {
  run tests/old-versions.sh redis40 6379 0
  [ "$status" -eq 0 ]
}

@test "Dumps and restores Redis 5.0" {
  run tests/old-versions.sh redis50 6379 1
  [ "$status" -eq 0 ]
}
