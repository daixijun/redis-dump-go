package redisdump

import (
	"bytes"
	"context"
	"log"
	"regexp"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"
)

func testEqString(a, b []string) bool {

	if a == nil && b == nil {
		return true
	}

	if a == nil || b == nil {
		return false
	}

	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}

func testEqUint8(a, b []uint8) bool {
	// If one is nil, the other must also be nil.
	if (a == nil) != (b == nil) {
		return false
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}

func TestStringToRedisCmd(t *testing.T) {
	type testCase struct {
		key, value string
		expected   []string
	}

	testCases := []testCase{
		{key: "city", value: "Paris", expected: []string{"SET", "city", "Paris"}},
		{key: "fullname", value: "Jean-Paul Sartre", expected: []string{"SET", "fullname", "Jean-Paul Sartre"}},
		{key: "unicode", value: "😈", expected: []string{"SET", "unicode", "😈"}},
	}

	for _, test := range testCases {
		res := stringToRedisCmd(test.key, test.value)
		if !testEqString(res, test.expected) {
			t.Errorf("Failed generating redis command from string for: %s %s", test.key, test.value)
		}
	}
}

func TestHashToRedisCmds(t *testing.T) {
	type testCase struct {
		key       string
		value     map[string]string
		cmdMaxLen int
		expected  [][]string
	}

	testCases := []testCase{
		{key: "Paris", value: map[string]string{"country": "France", "weather": "sunny", "poi": "Tour Eiffel"}, cmdMaxLen: 1, expected: [][]string{{"HSET", "Paris", "country", "France"}, {"HSET", "Paris", "weather", "sunny"}, {"HSET", "Paris", "poi", "Tour Eiffel"}}},
		{key: "Paris", value: map[string]string{"country": "France", "weather": "sunny", "poi": "Tour Eiffel"}, cmdMaxLen: 2, expected: [][]string{{"HSET", "Paris", "country", "France", "weather", "sunny"}, {"HSET", "Paris", "poi", "Tour Eiffel"}}},
		{key: "Paris", value: map[string]string{"country": "France", "weather": "sunny", "poi": "Tour Eiffel"}, cmdMaxLen: 3, expected: [][]string{{"HSET", "Paris", "country", "France", "weather", "sunny", "poi", "Tour Eiffel"}}},
		{key: "Paris", value: map[string]string{"country": "France", "weather": "sunny", "poi": "Tour Eiffel"}, cmdMaxLen: 4, expected: [][]string{{"HSET", "Paris", "country", "France", "weather", "sunny", "poi", "Tour Eiffel"}}},
	}

	for _, test := range testCases {
		res := hashToRedisCmds(test.key, test.value, test.cmdMaxLen)
		for i := 0; i < len(res); i++ {
			for j := 2; j < len(res[i]); j += 2 {
				found := false
				for k := 0; k < len(test.expected); k++ {
					for l := 2; l < len(test.expected[k]); l += 2 {
						if res[i][j] == test.expected[k][l] && res[i][j+1] == test.expected[k][l+1] {
							found = true
						}
					}
				}

				if found == false {
					t.Errorf("Failed generating redis command from Hash for: %s %s, got %s", test.key, test.value, res)
				}
			}
		}
	}
}

func TestHashToRedisCmdsIsDeterministic(t *testing.T) {
	val := map[string]string{"d": "4", "b": "2", "a": "1", "c": "3"}
	expected := [][]string{
		{"HSET", "h", "a", "1", "b", "2"},
		{"HSET", "h", "c", "3", "d", "4"},
	}

	for i := 0; i < 20; i++ {
		got := hashToRedisCmds("h", val, 2)
		if len(got) != len(expected) {
			t.Fatalf("iteration %d: expected %d commands, got %d", i, len(expected), len(got))
		}
		for j := range expected {
			if !testEqString(got[j], expected[j]) {
				t.Fatalf("iteration %d: expected %v, got %v", i, expected, got)
			}
		}
	}
}

func TestSetToRedisCmds(t *testing.T) {
	type testCase struct {
		key       string
		value     []string
		cmdMaxLen int
		expected  [][]string
	}

	testCases := []testCase{
		{key: "myset", value: []string{"1", "2", "3"}, cmdMaxLen: 1, expected: [][]string{{"SADD", "myset", "1"}, {"SADD", "myset", "2"}, {"SADD", "myset", "3"}}},
		{key: "myset", value: []string{"1", "2", "3"}, cmdMaxLen: 2, expected: [][]string{{"SADD", "myset", "1", "2"}, {"SADD", "myset", "3"}}},
		{key: "myset", value: []string{"1", "2", "3"}, cmdMaxLen: 3, expected: [][]string{{"SADD", "myset", "1", "2", "3"}}},
		{key: "myset", value: []string{"1", "2", "3"}, cmdMaxLen: 4, expected: [][]string{{"SADD", "myset", "1", "2", "3"}}},
	}

	for _, testCase := range testCases {
		res := setToRedisCmds(testCase.key, testCase.value, testCase.cmdMaxLen)
		if len(testCase.expected) != len(res) {
			t.Errorf("Failed generating redis command from SET for %s %s %d: got %s", testCase.key, testCase.value, testCase.cmdMaxLen, res)
			continue
		}

		for i := 0; i < len(testCase.expected); i++ {
			if len(testCase.expected[i]) != len(res[i]) {
				t.Errorf("Failed generating redis command from SET for %s %s %d: got %s", testCase.key, testCase.value, testCase.cmdMaxLen, res)
				continue
			}
			for j := 0; j < len(testCase.expected[i]); j++ {
				if res[i][j] != testCase.expected[i][j] {
					t.Errorf("Failed generating redis command from SET for %s %s %d: got %s", testCase.key, testCase.value, testCase.cmdMaxLen, res)
				}
			}
		}
	}
}

func TestZsetToRedisCmds(t *testing.T) {
	type testCase struct {
		key       string
		value     []string
		cmdMaxLen int
		expected  [][]string
	}

	testCases := []testCase{
		{key: "todo", value: []string{"task1", "1", "task2", "2", "task3", "3"}, cmdMaxLen: 1, expected: [][]string{{"ZADD", "todo", "1", "task1"}, {"ZADD", "todo", "2", "task2"}, {"ZADD", "todo", "3", "task3"}}},
		{key: "todo", value: []string{"task1", "1", "task2", "2", "task3", "3"}, cmdMaxLen: 2, expected: [][]string{{"ZADD", "todo", "1", "task1", "2", "task2"}, {"ZADD", "todo", "3", "task3"}}},
		{key: "todo", value: []string{"task1", "1", "task2", "2", "task3", "3"}, cmdMaxLen: 3, expected: [][]string{{"ZADD", "todo", "1", "task1", "2", "task2", "3", "task3"}}},
		{key: "todo", value: []string{"task1", "1", "task2", "2", "task3", "3"}, cmdMaxLen: 4, expected: [][]string{{"ZADD", "todo", "1", "task1", "2", "task2", "3", "task3"}}},
	}

	for _, testCase := range testCases {
		res := zsetToRedisCmds(testCase.key, testCase.value, testCase.cmdMaxLen)
		if len(testCase.expected) != len(res) {
			t.Errorf("Failed generating redis command from ZSET for %s %s %d: got %s", testCase.key, testCase.value, testCase.cmdMaxLen, res)
			continue
		}
		for i := 0; i < len(res); i++ {
			if len(testCase.expected[i]) != len(res[i]) {
				t.Errorf("Failed generating redis command from ZSET for %s %s %d: got %s", testCase.key, testCase.value, testCase.cmdMaxLen, res)
				continue
			}
			for j := 2; j < len(res[i]); j += 2 {
				found := false
				if res[i][j] == testCase.expected[i][j] && res[i][j+1] == testCase.expected[i][j+1] {
					found = true
				}

				if found == false {
					t.Errorf("Failed generating redis command from ZSet for: %s %s %d, got %s", testCase.key, testCase.value, testCase.cmdMaxLen, res)
				}
			}
		}
	}
}

func TestStreamToRedisCmds(t *testing.T) {
	type testCase struct {
		key      string
		entries  []streamEntry
		expected [][]string
	}

	testCases := []testCase{
		{
			key:      "mystream",
			entries:  []streamEntry{},
			expected: [][]string{},
		},
		{
			key: "mystream",
			entries: []streamEntry{
				{ID: "1-1", Fields: []string{"field1", "value1"}},
				{ID: "2-2", Fields: []string{"field2", "value2", "field3", "value3"}},
			},
			expected: [][]string{
				{"XADD", "mystream", "1-1", "field1", "value1"},
				{"XADD", "mystream", "2-2", "field2", "value2", "field3", "value3"},
			},
		},
	}

	for _, testCase := range testCases {
		res := streamToRedisCmds(testCase.key, testCase.entries)
		if len(res) != len(testCase.expected) {
			t.Errorf("Failed generating redis command from stream for %s: got %s", testCase.key, res)
			continue
		}
		for i := range testCase.expected {
			if !testEqString(res[i], testCase.expected[i]) {
				t.Errorf("Failed generating redis command from stream for %s: got %s", testCase.key, res)
			}
		}
	}
}

func TestDumpToRedisCmds(t *testing.T) {
	if res := dumpToRedisCmds("key", ""); res != nil {
		t.Errorf("expected no command for an empty payload, got %v", res)
	}

	res := dumpToRedisCmds("key", "payload")
	expected := [][]string{{"RESTORE", "key", "0", "payload", "REPLACE"}}
	if len(res) != 1 || !testEqString(res[0], expected[0]) {
		t.Errorf("expected %v, got %v", expected, res)
	}
}

func TestRESPSerializer(t *testing.T) {
	type testCase struct {
		command  []string
		expected string
	}

	testCases := []testCase{
		{command: []string{"SET", "key", "value"}, expected: "*3\r\n$3\r\nSET\r\n$3\r\nkey\r\n$5\r\nvalue\r\n"},
		{command: []string{"SET", "key1", "😈"}, expected: "*3\r\n$3\r\nSET\r\n$4\r\nkey1\r\n$4\r\n😈\r\n"},
	}

	for _, test := range testCases {
		s := RESPSerializer(test.command)
		if s != test.expected {
			t.Errorf("Failed serializing command to redis protocol: expected %s, got %s", test.expected, s)
		}
	}
}

func TestRedisCmdSerializer(t *testing.T) {
	type testCase struct {
		command  []string
		expected string
	}

	testCases := []testCase{
		{command: []string{"HELLO"}, expected: "HELLO"},
		{command: []string{"HGETALL", "key"}, expected: "HGETALL key"},
		{command: []string{"SET", "key name 1", "key value 1"}, expected: "SET \"key name 1\" \"key value 1\""},
		{command: []string{"SET", "key", ""}, expected: "SET key \"\""},
		{command: []string{"HSET", "key1", "key value 1"}, expected: "HSET key1 \"key value 1\""},
		{command: []string{"SET", "json", `{"a":"b c","d":"e"}`}, expected: `SET json "{\"a\":\"b c\",\"d\":\"e\"}"`},
		{command: []string{"SET", "key", "line1\nline2"}, expected: `SET key "line1\nline2"`},
		{command: []string{"SET", "key", `back\slash`}, expected: `SET key "back\\slash"`},
		{command: []string{"SET", "key", "tab\there"}, expected: `SET key "tab\there"`},
		{command: []string{"SET", "key", "sur😈prise"}, expected: "SET key sur😈prise"},
		{command: []string{"SET", "key", "bin \xff value"}, expected: "SET key \"bin \xff value\""},
		{command: []string{"RESTORE", "key", "0", "\x00\x1f\x7f\xff", "REPLACE"}, expected: "RESTORE key 0 \"\\x00\\x1f\\x7f\xff\" REPLACE"},
	}

	for _, test := range testCases {
		s := RedisCmdSerializer(test.command)
		if s != test.expected {
			t.Errorf("Failed serializing command to redis protocol: expected %s, got %s", test.expected, s)
		}
	}
}

func TestParseKeyspaceInfo(t *testing.T) {
	keyspaceInfo := `# Keyspace
	db0:keys=2,expires=1,avg_ttl=1009946407050
	db2:keys=1,expires=0,avg_ttl=0`

	dbIds, err := parseKeyspaceInfo(keyspaceInfo)
	if err != nil {
		t.Errorf("Failed parsing keyspaceInfo %s", err.Error())
	}
	if !testEqUint8(dbIds, []uint8{0, 2}) {
		t.Errorf("Failed parsing keyspaceInfo: got %v", dbIds)
	}
}

func TestRedisOptions(t *testing.T) {
	const nWorkers = 7

	base := func(u, p string, tls *TlsHandler, db *uint8) (*redis.Options, error) {
		return redisOptions(u, p, tls, db, nWorkers)
	}

	o, err := base("", "", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.Username != "" || o.Password != "" || o.TLSConfig != nil || o.DB != 0 {
		t.Errorf("unexpected defaults: %+v", o)
	}
	if o.PoolSize != nWorkers+1 || o.Protocol != 2 || o.MaxRetries != -1 {
		t.Errorf("unexpected pool/retry settings: %+v", o)
	}

	o, _ = base("alice", "secret", nil, ptrUint8(3))
	if o.Username != "alice" || o.Password != "secret" || o.DB != 3 {
		t.Errorf("credentials/db not applied: %+v", o)
	}

	o, err = base("", "", &TlsHandler{}, nil)
	if err != nil {
		t.Fatalf("unexpected TLS error: %v", err)
	}
	if o.TLSConfig == nil {
		t.Errorf("TLS config not applied: %+v", o)
	}
}

func ptrUint8(v uint8) *uint8 { return &v }

type mockRedisClient struct{}

func (m *mockRedisClient) Close() error { return nil }

func (m *mockRedisClient) Scan(ctx context.Context, cursor uint64, match string, count int64) ([]string, uint64, error) {
	return nil, 0, nil
}

func (m *mockRedisClient) Do(ctx context.Context, args ...interface{}) (interface{}, error) {
	cmd := args[0].(string)
	switch cmd {
	case "TYPE":
		key := args[1].(string)
		for _, tp := range []string{"string", "list", "zset", "stream"} {
			if strings.Contains(key, tp) {
				return tp, nil
			}
		}
		return "", nil
	case "GET":
		return "stringvalue", nil
	case "TTL":
		return int64(5), nil
	case "KEYS":
		return []interface{}{"key1", "key2", "key3", "key4", "key5"}, nil
	case "LRANGE":
		return []interface{}{"listkey1", "listval1", "listkey2", "listval2"}, nil
	case "HGETALL", "SMEMBERS":
		return []interface{}{}, nil
	case "ZRANGEBYSCORE":
		return []interface{}{"listkey1", "1", "listkey2", "2"}, nil
	case "XRANGE":
		return []interface{}{
			[]interface{}{"1-1", []interface{}{"field1", "value1", "field2", "value2"}},
			[]interface{}{"2-2", []interface{}{"field3", "value3"}},
		}, nil
	case "DUMP":
		return "\x00dump\x01payload\x00", nil
	}
	return nil, nil
}

func TestDumpKeys(t *testing.T) {
	for i, testCase := range []struct {
		keys        []string
		withTTL     bool
		expectMatch string
	}{
		{
			[]string{"somestring"},
			false,
			"^SET somestring stringvalue\n$",
		},
		{
			[]string{"somestring", "somelist"},
			false,
			"^SET somestring stringvalue\nRPUSH somelist listkey1 listval1 listkey2 listval2\n$",
		},
		{
			[]string{"somestring"},
			true,
			"^SET somestring stringvalue\nEXPIREAT somestring [0-9]+\n$",
		},
		{
			[]string{"somezset"},
			false,
			"^ZADD somezset 1 listkey1 2 listkey2\n$",
		},
		{
			[]string{"somestream"},
			false,
			"^XADD somestream 1-1 field1 value1 field2 value2\nXADD somestream 2-2 field3 value3\n$",
		},
		{
			[]string{"somejson"},
			false,
			"^RESTORE somejson 0 \"\\\\x00dump\\\\x01payload\\\\x00\" REPLACE\n$",
		},
	} {
		var m mockRedisClient
		var b bytes.Buffer
		l := log.New(&b, "", 0)
		err := dumpKeys(context.Background(), &m, testCase.keys, testCase.withTTL, 5, l, RedisCmdSerializer)
		if err != nil {
			t.Errorf("received error %+v", err)
		}
		match, _ := regexp.MatchString(testCase.expectMatch, b.String())
		if !match {
			t.Errorf("test %d: expected to match %s, got %s", i, testCase.expectMatch, b.String())
		}
	}
}

func TestIntersectDBs(t *testing.T) {
	for i, testCase := range []struct {
		requested []uint8
		existing  []uint8
		expected  []uint8
		skipped   []uint8
	}{
		{[]uint8{1, 2, 3}, []uint8{0, 2, 3}, []uint8{2, 3}, []uint8{1}},
		{[]uint8{1, 2, 5}, []uint8{5, 1, 2}, []uint8{1, 2, 5}, nil},
		{[]uint8{4}, []uint8{0, 1, 2}, nil, []uint8{4}},
		{[]uint8{3, 5}, []uint8{3}, []uint8{3}, []uint8{5}},
		{nil, []uint8{0, 1}, nil, nil},
		{[]uint8{0}, nil, nil, []uint8{0}},
	} {
		dbs, skipped := intersectDBs(testCase.requested, testCase.existing)
		if !testEqUint8(dbs, testCase.expected) {
			t.Errorf("test %d: intersectDBs(%v, %v): expected %v, got %v", i, testCase.requested, testCase.existing, testCase.expected, dbs)
		}
		if !testEqUint8(skipped, testCase.skipped) {
			t.Errorf("test %d: intersectDBs(%v, %v): expected skipped %v, got %v", i, testCase.requested, testCase.existing, testCase.skipped, skipped)
		}
	}
}

func TestFormatDBs(t *testing.T) {
	for _, testCase := range []struct {
		dbs      []uint8
		expected string
	}{
		{[]uint8{3}, "3"},
		{[]uint8{3, 5}, "3,5"},
		{[]uint8{0, 1, 2, 15}, "0,1,2,15"},
		{nil, ""},
	} {
		if res := formatDBs(testCase.dbs); res != testCase.expected {
			t.Errorf("formatDBs(%v): expected %q, got %q", testCase.dbs, testCase.expected, res)
		}
	}
}

func TestScanKeysLegacy(t *testing.T) {
	for i, testCase := range []struct {
		n     int
		bSize int
		err   error
	}{
		{
			5,
			100,
			nil,
		},
		{
			5,
			4,
			nil,
		},
		{
			5,
			5,
			nil,
		},
	} {
		var m mockRedisClient
		keyBatches := make(chan []string)

		n := 0
		done := make(chan bool)
		go func() {
			for b := range keyBatches {
				n += len(b)
			}
			done <- true
		}()

		err := scanKeysLegacy(context.Background(), &m, 0, 100, "*", keyBatches, nil)
		close(keyBatches)
		<-done
		if err != testCase.err {
			t.Errorf("test %d, expected err to be %s, got %s", i, testCase.err, err)
		}
		if n != testCase.n {
			t.Errorf("test %d, expected %d keys, got %d", i, testCase.n, n)
		}
	}
}
