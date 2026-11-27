package redisdump

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

func ttlToRedisCmd(k string, val int64) []string {
	return []string{"EXPIREAT", k, fmt.Sprint(time.Now().Unix() + val)}
}

func stringToRedisCmd(k, val string) []string {
	return []string{"SET", k, val}
}

func hashToRedisCmds(hashKey string, val map[string]string, batchSize int) [][]string {
	cmds := [][]string{}

	// Field order is irrelevant to Redis, but iterating the map directly would
	// make dumps of the same data differ between runs. Sorting keeps dumps
	// reproducible and diffable.
	cmd := []string{"HSET", hashKey}
	n := 0
	for _, k := range slices.Sorted(maps.Keys(val)) {
		if n >= batchSize {
			n = 0
			cmds = append(cmds, cmd)
			cmd = []string{"HSET", hashKey}
		}
		cmd = append(cmd, k, val[k])
		n++
	}

	if n > 0 {
		cmds = append(cmds, cmd)
	}

	return cmds
}

func setToRedisCmds(setKey string, val []string, batchSize int) [][]string {
	cmds := [][]string{}
	cmd := []string{"SADD", setKey}
	n := 0
	for _, v := range val {
		if n >= batchSize {
			n = 0
			cmds = append(cmds, cmd)
			cmd = []string{"SADD", setKey}
		}
		cmd = append(cmd, v)
		n++
	}

	if n > 0 {
		cmds = append(cmds, cmd)
	}

	return cmds
}

func listToRedisCmds(listKey string, val []string, batchSize int) [][]string {
	cmds := [][]string{}
	cmd := []string{"RPUSH", listKey}
	n := 0
	for _, v := range val {
		if n >= batchSize {
			n = 0
			cmds = append(cmds, cmd)
			cmd = []string{"RPUSH", listKey}
		}
		cmd = append(cmd, v)
		n++
	}

	if n > 0 {
		cmds = append(cmds, cmd)
	}

	return cmds
}

// We break down large ZSETs to multiple ZADD commands

func zsetToRedisCmds(zsetKey string, val []string, batchSize int) [][]string {
	cmds := [][]string{}
	var key string

	cmd := []string{"ZADD", zsetKey}
	n := 0
	for i, v := range val {
		if i%2 == 0 {
			key = v
			continue
		}

		if n >= batchSize {
			n = 0
			cmds = append(cmds, cmd)
			cmd = []string{"ZADD", zsetKey}
		}
		cmd = append(cmd, v, key)
		n++
	}

	if n > 0 {
		cmds = append(cmds, cmd)
	}

	return cmds
}

// streamEntry is a single entry of a Redis stream, as returned by XRANGE.
type streamEntry struct {
	ID     string
	Fields []string
}

// parseStreamEntries decodes the reply of XRANGE ([id, [field, value, ...]]).
// Field order is preserved so that XADD replays the stream verbatim.
func parseStreamEntries(raw interface{}) ([]streamEntry, error) {
	arr, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected XRANGE reply type %T", raw)
	}

	entries := make([]streamEntry, 0, len(arr))
	for _, item := range arr {
		tuple, ok := item.([]interface{})
		if !ok || len(tuple) != 2 {
			return nil, fmt.Errorf("unexpected XRANGE entry type %T", item)
		}

		fields, ok := tuple[1].([]interface{})
		if !ok {
			return nil, fmt.Errorf("unexpected XRANGE fields type %T", tuple[1])
		}

		entry := streamEntry{
			ID:     fmt.Sprint(tuple[0]),
			Fields: make([]string, 0, len(fields)),
		}
		for _, f := range fields {
			entry.Fields = append(entry.Fields, fmt.Sprint(f))
		}
		entries = append(entries, entry)
	}

	return entries, nil
}

// We replay streams by adding each entry back with its original ID
func streamToRedisCmds(streamKey string, entries []streamEntry) [][]string {
	cmds := make([][]string, 0, len(entries))

	for _, entry := range entries {
		cmd := []string{"XADD", streamKey, entry.ID}
		cmd = append(cmd, entry.Fields...)
		cmds = append(cmds, cmd)
	}

	return cmds
}

// dumpToRedisCmds builds the RESTORE command for a serialized key.
// An empty payload means the key disappeared between TYPE and DUMP.
func dumpToRedisCmds(key, payload string) [][]string {
	if payload == "" {
		return nil
	}

	return [][]string{{"RESTORE", key, "0", payload, "REPLACE"}}
}

type Serializer func([]string) string

// cmdArgNeedsQuoting reports whether arg must be quoted for redis-cli's inline parser
func cmdArgNeedsQuoting(arg string) bool {
	if len(arg) == 0 {
		return true
	}

	for i := 0; i < len(arg); i++ {
		c := arg[i]
		if c < 0x20 || c == 0x7f || c == ' ' || c == '"' || c == '\'' || c == '\\' {
			return true
		}
	}

	return false
}

const hexDigits = "0123456789abcdef"

// quoteCmdArg quotes and escapes arg the way redis-cli's inline parser expects,
// including \xHH escapes for control bytes so binary-safe payloads (RESTORE)
// survive. It iterates over bytes so non UTF-8 values are preserved.
func quoteCmdArg(arg string) string {
	buf := strings.Builder{}
	buf.WriteByte('"')
	for i := 0; i < len(arg); i++ {
		switch c := arg[i]; c {
		case '\\', '"':
			buf.WriteByte('\\')
			buf.WriteByte(c)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if c < 0x20 || c == 0x7f {
				buf.WriteString(`\x`)
				buf.WriteByte(hexDigits[c>>4])
				buf.WriteByte(hexDigits[c&0x0f])
			} else {
				buf.WriteByte(c)
			}
		}
	}
	buf.WriteByte('"')

	return buf.String()
}

// RedisCmdSerializer will serialize cmd to a string with redis commands
func RedisCmdSerializer(cmd []string) string {
	if len(cmd) == 0 {
		return ""
	}

	buf := strings.Builder{}
	buf.WriteString(cmd[0])
	for i := 1; i < len(cmd); i++ {
		buf.WriteString(" ")
		if cmdArgNeedsQuoting(cmd[i]) {
			buf.WriteString(quoteCmdArg(cmd[i]))
		} else {
			buf.WriteString(cmd[i])
		}
	}

	return buf.String()
}

// RESPSerializer will serialize cmd to RESP
func RESPSerializer(cmd []string) string {
	buf := strings.Builder{}
	buf.WriteString("*" + strconv.Itoa(len(cmd)) + "\r\n")
	for _, arg := range cmd {
		buf.WriteString("$" + strconv.Itoa(len(arg)) + "\r\n" + arg + "\r\n")
	}
	return buf.String()
}

// redisClient is the subset of go-redis functionality used by the dumper.
// Keeping it as a narrow interface (rather than *redis.Client) is what makes
// the dumper testable without a live server.
type redisClient interface {
	Do(ctx context.Context, args ...interface{}) (interface{}, error)
	Scan(ctx context.Context, cursor uint64, match string, count int64) ([]string, uint64, error)
	Close() error
}

// goRedisClient adapts *redis.Client to redisClient.
type goRedisClient struct {
	*redis.Client
}

func (c goRedisClient) Do(ctx context.Context, args ...interface{}) (interface{}, error) {
	return c.Client.Do(ctx, args...).Result()
}

func (c goRedisClient) Scan(ctx context.Context, cursor uint64, match string, count int64) ([]string, uint64, error) {
	return c.Client.Scan(ctx, cursor, match, count).Result()
}

func doString(ctx context.Context, client redisClient, args ...interface{}) (string, error) {
	v, err := client.Do(ctx, args...)
	if err != nil {
		return "", err
	}

	switch v := v.(type) {
	case string:
		return v, nil
	case nil:
		return "", nil
	default:
		return fmt.Sprint(v), nil
	}
}

func doStringSlice(ctx context.Context, client redisClient, args ...interface{}) ([]string, error) {
	v, err := client.Do(ctx, args...)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}

	arr, ok := v.([]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected reply type %T for %s", v, args[0])
	}

	out := make([]string, len(arr))
	for i, item := range arr {
		out[i] = fmt.Sprint(item)
	}

	return out, nil
}

func doInt64(ctx context.Context, client redisClient, args ...interface{}) (int64, error) {
	v, err := client.Do(ctx, args...)
	if err != nil {
		return 0, err
	}

	switch v := v.(type) {
	case int64:
		return v, nil
	case nil:
		return 0, nil
	default:
		return 0, fmt.Errorf("unexpected reply type %T for %s", v, args[0])
	}
}

func dumpKeys(ctx context.Context, client redisClient, keys []string, withTTL bool, batchSize int, logger *log.Logger, serializer Serializer) error {
	var err error

	for _, key := range keys {
		var redisCmds [][]string
		keyType := ""

		keyType, err = doString(ctx, client, "TYPE", key)
		if err != nil {
			return err
		}
		switch keyType {
		case "string":
			var val string
			if val, err = doString(ctx, client, "GET", key); err != nil {
				return err
			}
			redisCmds = [][]string{stringToRedisCmd(key, val)}

		case "list":
			var val []string
			if val, err = doStringSlice(ctx, client, "LRANGE", key, "0", "-1"); err != nil {
				return err
			}
			redisCmds = listToRedisCmds(key, val, batchSize)

		case "set":
			var val []string
			if val, err = doStringSlice(ctx, client, "SMEMBERS", key); err != nil {
				return err
			}
			redisCmds = setToRedisCmds(key, val, batchSize)

		case "hash":
			var pairs []string
			if pairs, err = doStringSlice(ctx, client, "HGETALL", key); err != nil {
				return err
			}
			val := make(map[string]string, len(pairs)/2)
			for i := 0; i+1 < len(pairs); i += 2 {
				val[pairs[i]] = pairs[i+1]
			}
			redisCmds = hashToRedisCmds(key, val, batchSize)

		case "zset":
			var val []string
			if val, err = doStringSlice(ctx, client, "ZRANGEBYSCORE", key, "-inf", "+inf", "WITHSCORES"); err != nil {
				return err
			}
			redisCmds = zsetToRedisCmds(key, val, batchSize)

		case "stream":
			raw, err := client.Do(ctx, "XRANGE", key, "-", "+")
			if err != nil {
				return err
			}
			val, err := parseStreamEntries(raw)
			if err != nil {
				return err
			}
			redisCmds = streamToRedisCmds(key, val)

		case "none":

		default:
			// Types that cannot be rebuilt from regular commands (vectorsets,
			// arrays, module types such as RedisJSON, TimeSeries or RedisBloom)
			// are dumped verbatim and restored with RESTORE.
			var val string
			if val, err = doString(ctx, client, "DUMP", key); err != nil {
				return err
			}
			redisCmds = dumpToRedisCmds(key, val)
		}

		for _, redisCmd := range redisCmds {
			logger.Print(serializer(redisCmd))
		}

		if withTTL {
			var ttl int64
			if ttl, err = doInt64(ctx, client, "TTL", key); err != nil {
				return err
			}
			if ttl > 0 {
				cmd := ttlToRedisCmd(key, ttl)
				logger.Print(serializer(cmd))
			}
		}
	}

	return nil
}

func dumpKeysWorker(ctx context.Context, client redisClient, keyBatches <-chan []string, withTTL bool, batchSize int, logger *log.Logger, serializer Serializer, errors chan<- error, done chan<- bool) {
	for keyBatch := range keyBatches {
		if err := dumpKeys(ctx, client, keyBatch, withTTL, batchSize, logger, serializer); err != nil {
			errors <- err
		}
	}
	done <- true
}

// ProgressNotification message indicates the progress in dumping the Redis server,
// and can be used to provide a progress visualisation such as a progress bar.
// Done is the number of items dumped, Total is the total number of items to dump.
type ProgressNotification struct {
	Db   uint8
	Done int
}

func parseKeyspaceInfo(keyspaceInfo string) ([]uint8, error) {
	var dbs []uint8

	scanner := bufio.NewScanner(strings.NewReader(keyspaceInfo))

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if !strings.HasPrefix(line, "db") {
			continue
		}

		dbIndexString := line[2:strings.IndexAny(line, ":")]
		dbIndex, err := strconv.ParseUint(dbIndexString, 10, 8)
		if err != nil {
			return nil, err
		}

		dbs = append(dbs, uint8(dbIndex))
	}

	return dbs, nil
}

func getDBIndexes(ctx context.Context, client redisClient) ([]uint8, error) {
	ks, err := doString(ctx, client, "INFO", "keyspace")
	if err != nil {
		return nil, err
	}

	return parseKeyspaceInfo(ks)
}

func scanKeys(ctx context.Context, client redisClient, db uint8, keyBatchSize int, filter string, keyBatches chan<- []string, progressNotifications chan<- ProgressNotification) error {
	var cursor uint64

	nProcessed := 0
	var keyBatch []string
	for {
		keys, next, err := client.Scan(ctx, cursor, filter, int64(keyBatchSize))
		if err != nil {
			return err
		}

		for _, key := range keys {
			keyBatch = append(keyBatch, key)
			if len(keyBatch) >= keyBatchSize {
				nProcessed += len(keyBatch)
				keyBatches <- keyBatch
				keyBatch = nil
				progressNotifications <- ProgressNotification{Db: db, Done: nProcessed}
			}
		}

		cursor = next
		if cursor == 0 {
			break
		}
	}

	keyBatches <- keyBatch
	nProcessed += len(keyBatch)
	progressNotifications <- ProgressNotification{Db: db, Done: nProcessed}

	return nil
}

func scanKeysLegacy(ctx context.Context, client redisClient, db uint8, keyBatchSize int, filter string, keyBatches chan<- []string, progressNotifications chan<- ProgressNotification) error {
	keys, err := doStringSlice(ctx, client, "KEYS", filter)
	if err != nil {
		return err
	}

	for i := 0; i < len(keys); i += keyBatchSize {
		batchEnd := min(i+keyBatchSize, len(keys))
		keyBatches <- keys[i:batchEnd]
		if progressNotifications != nil {
			progressNotifications <- ProgressNotification{db, i}
		}
	}

	return nil
}

// redisOptions builds the go-redis options for a connection to db.
// Timeouts and retries are set explicitly so that dumping a large key gets a
// generous read window instead of go-redis' 5s default, and so that a failed
// command is reported rather than silently retried.
func redisOptions(redisUsername string, redisPassword string, tlsHandler *TlsHandler, db *uint8, nWorkers int) (*redis.Options, error) {
	opts := &redis.Options{
		DialTimeout:  5 * time.Minute,
		ReadTimeout:  5 * time.Minute,
		WriteTimeout: 5 * time.Minute,
		// The scanner shares this client with the workers: one connection per
		// worker plus one for the SCAN loop keeps the scanner from waiting on
		// a busy pool.
		PoolSize:   nWorkers + 1,
		Protocol:   2, // RESP2 keeps replies in the flat shapes parsed below
		MaxRetries: -1,
	}

	if redisPassword != "" {
		opts.Password = redisPassword
		if redisUsername != "" {
			opts.Username = redisUsername
		}
	}

	if tlsHandler != nil {
		tlsCfg, err := tlsConfig(tlsHandler)
		if err != nil {
			return nil, err
		}
		opts.TLSConfig = tlsCfg
	}

	if db != nil {
		opts.DB = int(*db)
	}

	return opts, nil
}

func newClient(host string, port int, opts *redis.Options) redisClient {
	opts.Addr = net.JoinHostPort(host, strconv.Itoa(port))

	return goRedisClient{redis.NewClient(opts)}
}

func dumpDB(ctx context.Context, client redisClient, db *uint8, filter string, nWorkers int, withTTL bool, batchSize int, noscan bool, logger *log.Logger, serializer Serializer, progress chan<- ProgressNotification) error {
	logger.Print(serializer([]string{"SELECT", fmt.Sprint(*db)}))

	errors := make(chan error)
	nErrors := 0
	errorsDone := make(chan struct{})
	go func() {
		defer close(errorsDone)
		for err := range errors {
			fmt.Fprintln(os.Stderr, "Error: "+err.Error())
			nErrors++
		}
	}()

	done := make(chan bool)
	keyBatches := make(chan []string)
	for i := 0; i < nWorkers; i++ {
		go dumpKeysWorker(ctx, client, keyBatches, withTTL, batchSize, logger, serializer, errors, done)
	}

	var scanErr error
	if noscan {
		scanErr = scanKeysLegacy(ctx, client, *db, 100, filter, keyBatches, progress)
	} else {
		scanErr = scanKeys(ctx, client, *db, 100, filter, keyBatches, progress)
	}
	close(keyBatches)

	for i := 0; i < nWorkers; i++ {
		<-done
	}
	close(errors)
	<-errorsDone

	if scanErr != nil {
		return scanErr
	}
	if nErrors > 0 {
		return fmt.Errorf("failed to dump %d key batch(es) of database %d", nErrors, *db)
	}

	return nil
}

type Host struct {
	Host       string
	Port       int
	Username   string
	Password   string
	TlsHandler *TlsHandler
}

// intersectDBs returns the databases of requested that are also in existing,
// preserving the order of requested, along with the ones that were dropped.
func intersectDBs(requested, existing []uint8) (dbs []uint8, skipped []uint8) {
	hasKeys := make(map[uint8]bool, len(existing))
	for _, db := range existing {
		hasKeys[db] = true
	}

	for _, db := range requested {
		if hasKeys[db] {
			dbs = append(dbs, db)
		} else {
			skipped = append(skipped, db)
		}
	}

	return dbs, skipped
}

// formatDBs renders a list of database indexes as "1,2,5".
func formatDBs(dbs []uint8) string {
	parts := make([]string, len(dbs))
	for i, db := range dbs {
		parts[i] = strconv.Itoa(int(db))
	}

	return strings.Join(parts, ",")
}

// warnSkippedDBs reports the requested databases that contain no keys.
func warnSkippedDBs(skipped []uint8, silent bool) {
	if silent || len(skipped) == 0 {
		return
	}

	label, verb := "database", "has"
	if len(skipped) > 1 {
		label, verb = "databases", "have"
	}

	fmt.Fprintf(os.Stderr, "Warning: %s %s %s no keys, skipped\n", label, formatDBs(skipped), verb)
}

// DumpServer dumps all Keys from the redis server given by redisURL,
// to the Logger logger. Only databases that actually contain keys are
// dumped: if dbs is empty every such database is dumped, otherwise only the
// ones listed in dbs. Progress notification informations are regularly sent
// to the channel progressNotifications
func DumpServer(ctx context.Context, s Host, dbs []uint8, filter string, nWorkers int, withTTL bool, batchSize int, noscan bool, silent bool, logger *log.Logger, serializer func([]string) string, progress chan<- ProgressNotification) error {
	opts, err := redisOptions(s.Username, s.Password, s.TlsHandler, nil, nWorkers)
	if err != nil {
		return err
	}

	client := newClient(s.Host, s.Port, opts)
	existingDBs, err := getDBIndexes(ctx, client)
	client.Close()
	if err != nil {
		return err
	}

	if len(dbs) == 0 {
		dbs = existingDBs
	} else {
		var skipped []uint8
		dbs, skipped = intersectDBs(dbs, existingDBs)
		warnSkippedDBs(skipped, silent)
	}

	var dumpErr error
	for _, db := range dbs {
		opts, err := redisOptions(s.Username, s.Password, s.TlsHandler, &db, nWorkers)
		if err != nil {
			return err
		}

		client := newClient(s.Host, s.Port, opts)
		defer client.Close()

		// Keep dumping the remaining databases even if one of them failed,
		// so that a single bad key does not prevent a partial recovery.
		if err = dumpDB(ctx, client, &db, filter, nWorkers, withTTL, batchSize, noscan, logger, serializer, progress); err != nil && dumpErr == nil {
			dumpErr = err
		}
	}

	return dumpErr
}
