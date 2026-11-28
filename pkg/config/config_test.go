package config

import (
	"reflect"
	"testing"
)

func TestFromFlags(t *testing.T) {
	testCases := []struct {
		args []string
		conf Config
	}{
		{
			[]string{},
			Config{
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-db", "2"},
			Config{
				Dbs:       []uint8{2},
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-ttl=false"},
			Config{
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   false,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-host", "redis", "-port", "1234", "-batchSize", "10", "-n", "5", "-output", "commands"},
			Config{
				Host:      "redis",
				Port:      1234,
				Filter:    "*",
				BatchSize: 10,
				NWorkers:  5,
				WithTTL:   true,
				Output:    "commands",
				Insecure:  false,
			},
		},
		{
			[]string{"-host", "redis", "-port", "1234", "-batchSize", "10", "-user", "test", "-insecure"},
			Config{
				Host:      "redis",
				Port:      1234,
				Filter:    "*",
				BatchSize: 10,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Username:  "test",
				Insecure:  true,
			},
		},
		{
			[]string{"-host", "redis", "-port", "1234", "-batchSize", "10", "-user", "test"},
			Config{
				Host:      "redis",
				Port:      1234,
				Filter:    "*",
				BatchSize: 10,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Username:  "test",
			},
		},
		{
			[]string{"-db", "1"},
			Config{
				Dbs:       []uint8{1},
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-h"},
			Config{
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Help:      true,
				Insecure:  false,
			},
		},
		{
			[]string{"-db", "1-3"},
			Config{
				Dbs:       []uint8{1, 2, 3},
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-db", "1,2,5"},
			Config{
				Dbs:       []uint8{1, 2, 5},
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-db", "0-2, 5"},
			Config{
				Dbs:       []uint8{0, 1, 2, 5},
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-out", "dump.resp"},
			Config{
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Out:       "dump.resp",
				Insecure:  false,
			},
		},
		{
			[]string{"-version"},
			Config{
				Host:      "127.0.0.1",
				Port:      6379,
				Filter:    "*",
				BatchSize: 1000,
				NWorkers:  10,
				WithTTL:   true,
				Output:    "resp",
				Insecure:  false,
				Version:   true,
			},
		},
	}

	for i, testCase := range testCases {
		cfg, _, _ := FromFlags("redis-dump-go", testCase.args)
		if reflect.DeepEqual(cfg, testCase.conf) != true {
			t.Errorf("test %d: failed parsing config - expected , got: \n%+v\n%+v", i, testCase.conf, cfg)
		}
	}
}

func TestParseDbs(t *testing.T) {
	testCases := []struct {
		spec     string
		expected []uint8
		err      bool
	}{
		{spec: "", expected: nil},
		{spec: "-1", expected: nil},
		{spec: "0", expected: []uint8{0}},
		{spec: "2", expected: []uint8{2}},
		{spec: "1-5", expected: []uint8{1, 2, 3, 4, 5}},
		{spec: "1,2,5", expected: []uint8{1, 2, 5}},
		{spec: "1-2,2,1", expected: []uint8{1, 2}},
		{spec: " 0 - 2 , 5 ", expected: []uint8{0, 1, 2, 5}},
		{spec: "255", expected: []uint8{255}},
		{spec: "a", err: true},
		{spec: "1-a", err: true},
		{spec: "5-1", err: true},
		{spec: "256", err: true},
		{spec: "-2", err: true},
		{spec: "1,,2", err: true},
		{spec: "1-", err: true},
	}

	for _, testCase := range testCases {
		dbs, err := parseDbs(testCase.spec)
		if testCase.err {
			if err == nil {
				t.Errorf("parseDbs(%q): expected an error, got %v", testCase.spec, dbs)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseDbs(%q): unexpected error %s", testCase.spec, err)
			continue
		}
		if !reflect.DeepEqual(dbs, testCase.expected) {
			t.Errorf("parseDbs(%q): expected %v, got %v", testCase.spec, testCase.expected, dbs)
		}
	}
}
