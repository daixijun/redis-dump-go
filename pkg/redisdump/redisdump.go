package redisdump

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	radix "github.com/mediocregopher/radix/v3"
)

func ttlToRedisCmd(k string, val int64) []string {
	return []string{"EXPIREAT", k, fmt.Sprint(time.Now().Unix() + val)}
}

func stringToRedisCmd(k, val string) []string {
	return []string{"SET", k, val}
}

func hashToRedisCmds(hashKey string, val map[string]string, batchSize int) [][]string {
	cmds := [][]string{}

	cmd := []string{"HSET", hashKey}
	n := 0
	for k, v := range val {
		if n >= batchSize {
			n = 0
			cmds = append(cmds, cmd)
			cmd = []string{"HSET", hashKey}
		}
		cmd = append(cmd, k, v)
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

// UnmarshalRESP decodes a stream entry ([id, [field, value, ...]]) as returned by XRANGE.
func (e *streamEntry) UnmarshalRESP(br *bufio.Reader) error {
	return radix.Tuple{&e.ID, &e.Fields}.UnmarshalRESP(br)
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

type radixCmder func(rcv interface{}, cmd string, args ...string) radix.CmdAction

func dumpKeys(client radix.Client, cmd radixCmder, keys []string, withTTL bool, batchSize int, logger *log.Logger, serializer Serializer) error {
	var err error

	for _, key := range keys {
		var redisCmds [][]string
		keyType := ""

		err = client.Do(cmd(&keyType, "TYPE", key))
		if err != nil {
			return err
		}
		switch keyType {
		case "string":
			var val string
			if err = client.Do(cmd(&val, "GET", key)); err != nil {
				return err
			}
			redisCmds = [][]string{stringToRedisCmd(key, val)}

		case "list":
			var val []string
			if err = client.Do(cmd(&val, "LRANGE", key, "0", "-1")); err != nil {
				return err
			}
			redisCmds = listToRedisCmds(key, val, batchSize)

		case "set":
			var val []string
			if err = client.Do(cmd(&val, "SMEMBERS", key)); err != nil {
				return err
			}
			redisCmds = setToRedisCmds(key, val, batchSize)

		case "hash":
			var val map[string]string
			if err = client.Do(cmd(&val, "HGETALL", key)); err != nil {
				return err
			}
			redisCmds = hashToRedisCmds(key, val, batchSize)

		case "zset":
			var val []string
			if err = client.Do(cmd(&val, "ZRANGEBYSCORE", key, "-inf", "+inf", "WITHSCORES")); err != nil {
				return err
			}
			redisCmds = zsetToRedisCmds(key, val, batchSize)

		case "stream":
			var val []streamEntry
			if err = client.Do(cmd(&val, "XRANGE", key, "-", "+")); err != nil {
				return err
			}
			redisCmds = streamToRedisCmds(key, val)

		case "none":

		default:
			// Types that cannot be rebuilt from regular commands (vectorsets,
			// arrays, module types such as RedisJSON, TimeSeries or RedisBloom)
			// are dumped verbatim and restored with RESTORE.
			var val string
			if err = client.Do(cmd(&val, "DUMP", key)); err != nil {
				return err
			}
			redisCmds = dumpToRedisCmds(key, val)
		}

		for _, redisCmd := range redisCmds {
			logger.Print(serializer(redisCmd))
		}

		if withTTL {
			var ttl int64
			if err = client.Do(cmd(&ttl, "TTL", key)); err != nil {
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

func dumpKeysWorker(client radix.Client, keyBatches <-chan []string, withTTL bool, batchSize int, logger *log.Logger, serializer Serializer, errors chan<- error, done chan<- bool) {
	for keyBatch := range keyBatches {
		if err := dumpKeys(client, radix.Cmd, keyBatch, withTTL, batchSize, logger, serializer); err != nil {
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

func getDBIndexes(client *radix.Pool) ([]uint8, error) {
	var keyspaceInfo string
	if err := client.Do(radix.Cmd(&keyspaceInfo, "INFO", "keyspace")); err != nil {
		return nil, err
	}

	return parseKeyspaceInfo(keyspaceInfo)
}

func scanKeys(client radix.Client, cmd radixCmder, db uint8, keyBatchSize int, filter string, keyBatches chan<- []string, progressNotifications chan<- ProgressNotification) error {
	s := radix.NewScanner(client, radix.ScanOpts{Command: "SCAN", Pattern: filter, Count: keyBatchSize})

	nProcessed := 0
	var key string
	var keyBatch []string
	for s.Next(&key) {
		keyBatch = append(keyBatch, key)
		if len(keyBatch) >= keyBatchSize {
			nProcessed += len(keyBatch)
			keyBatches <- keyBatch
			keyBatch = nil
			progressNotifications <- ProgressNotification{Db: db, Done: nProcessed}
		}
	}

	keyBatches <- keyBatch
	nProcessed += len(keyBatch)
	progressNotifications <- ProgressNotification{Db: db, Done: nProcessed}

	return s.Close()
}

func min(a, b int) int {
	if a <= b {
		return a
	}
	return b
}

func scanKeysLegacy(client radix.Client, cmd radixCmder, db uint8, keyBatchSize int, filter string, keyBatches chan<- []string, progressNotifications chan<- ProgressNotification) error {
	var err error
	var keys []string
	if err = client.Do(cmd(&keys, "KEYS", filter)); err != nil {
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

// RedisURL builds a connect URL given a Host, port, db & password
func RedisURL(redisHost string, redisPort string) string {
	return fmt.Sprintf("redis://%s:%s", redisHost, redisPort)
}

func redisDialOpts(redisUsername string, redisPassword string, tlsHandler *TlsHandler, db *uint8) ([]radix.DialOpt, error) {
	dialOpts := []radix.DialOpt{
		radix.DialTimeout(5 * time.Minute),
	}
	if redisPassword != "" {
		if redisUsername != "" {
			dialOpts = append(dialOpts, radix.DialAuthUser(redisUsername, redisPassword))
		} else {
			dialOpts = append(dialOpts, radix.DialAuthPass(redisPassword))
		}
	}
	if tlsHandler != nil {
		tlsCfg, err := tlsConfig(tlsHandler)
		if err != nil {
			return nil, err
		}
		dialOpts = append(dialOpts, radix.DialUseTLS(tlsCfg))
	}

	if db != nil {
		dialOpts = append(dialOpts, radix.DialSelectDB(int(*db)))
	}

	return dialOpts, nil
}

func dumpDB(client radix.Client, db *uint8, filter string, nWorkers int, withTTL bool, batchSize int, noscan bool, logger *log.Logger, serializer Serializer, progress chan<- ProgressNotification) error {
	keyGenerator := scanKeys
	if noscan {
		keyGenerator = scanKeysLegacy
	}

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
		go dumpKeysWorker(client, keyBatches, withTTL, batchSize, logger, serializer, errors, done)
	}

	scanErr := keyGenerator(client, radix.Cmd, *db, 100, filter, keyBatches, progress)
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
func DumpServer(s Host, dbs []uint8, filter string, nWorkers int, withTTL bool, batchSize int, noscan bool, silent bool, logger *log.Logger, serializer func([]string) string, progress chan<- ProgressNotification) error {
	redisURL := RedisURL(s.Host, fmt.Sprint(s.Port))
	getConnFunc := func(db *uint8) func(network, addr string) (radix.Conn, error) {
		return func(network, addr string) (radix.Conn, error) {
			dialOpts, err := redisDialOpts(s.Username, s.Password, s.TlsHandler, db)
			if err != nil {
				return nil, err
			}

			return radix.Dial(network, addr, dialOpts...)
		}
	}

	client, err := radix.NewPool("tcp", redisURL, nWorkers, radix.PoolConnFunc(getConnFunc(nil)))
	if err != nil {
		return err
	}
	existingDBs, err := getDBIndexes(client)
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
		client, err := radix.NewPool("tcp", redisURL, nWorkers, radix.PoolConnFunc(getConnFunc(&db)))
		if err != nil {
			return err
		}
		defer client.Close()

		// Keep dumping the remaining databases even if one of them failed,
		// so that a single bad key does not prevent a partial recovery.
		if err = dumpDB(client, &db, filter, nWorkers, withTTL, batchSize, noscan, logger, serializer, progress); err != nil && dumpErr == nil {
			dumpErr = err
		}
	}

	return dumpErr
}
