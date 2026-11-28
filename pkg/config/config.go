package config

import (
	"bytes"
	"flag"
	"fmt"
	"strconv"
	"strings"
)

type Config struct {
	Host      string
	Port      int
	Dbs       []uint8
	Username  string
	Filter    string
	Noscan    bool
	BatchSize int
	NWorkers  int
	WithTTL   bool
	Output    string
	Out       string
	Silent    bool
	Tls       bool
	Insecure  bool
	CaCert    string
	Cert      string
	Key       string
	Help      bool
	Version   bool
}

func isFlagPassed(flags *flag.FlagSet, name string) bool {
	found := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

func FromFlags(progName string, args []string) (Config, string, error) {
	c := Config{}
	var dbSpec string

	flags := flag.NewFlagSet(progName, flag.ContinueOnError)
	var outBuf bytes.Buffer
	flags.SetOutput(&outBuf)

	flags.StringVar(&c.Host, "host", "127.0.0.1", "Server host")
	flags.IntVar(&c.Port, "port", 6379, "Server port")
	flags.StringVar(&dbSpec, "db", "", "Databases to dump - a single DB (2), a list (1,2,5) or a range (1-5). Only databases containing keys are dumped. Default: all databases")
	flags.StringVar(&c.Username, "user", "", "Username")
	flags.StringVar(&c.Filter, "filter", "*", "Key filter to use")
	flags.BoolVar(&c.Noscan, "noscan", false, "Use KEYS * instead of SCAN - for Redis <=2.8")
	flags.IntVar(&c.BatchSize, "batchSize", 1000, "HSET/RPUSH/SADD/ZADD only add 'batchSize' items at a time")
	flags.IntVar(&c.NWorkers, "n", 10, "Parallel workers")
	flags.BoolVar(&c.WithTTL, "ttl", true, "Preserve Keys TTL")
	flags.StringVar(&c.Output, "output", "resp", "Output type - can be resp or commands")
	flags.StringVar(&c.Out, "out", "", "Output file to write the dump to (default: stdout)")
	flags.BoolVar(&c.Silent, "s", false, "Silent mode (disable logging of progress / stats)")
	flags.BoolVar(&c.Tls, "tls", false, "Establish a secure TLS connection")
	flags.BoolVar(&c.Insecure, "insecure", false, "Allow insecure TLS connection by skipping cert validation")
	flags.StringVar(&c.CaCert, "cacert", "", "CA Certificate file to verify with")
	flags.StringVar(&c.Cert, "cert", "", "Private key file to authenticate with")
	flags.StringVar(&c.Key, "key", "", "SSL private key file path")
	flags.BoolVar(&c.Help, "h", false, "show help information")
	flags.BoolVar(&c.Version, "version", false, "print version and exit")
	flags.Usage = func() {
		fmt.Fprintf(&outBuf, "Usage: %s [OPTION]...\n", progName)
		flags.PrintDefaults()
	}

	err := flags.Parse(args)
	if err == nil {
		c.Dbs, err = parseDbs(dbSpec)
	}

	if c.Help {
		flags.Usage()
	}

	return c, outBuf.String(), err
}

// parseDbs parses a database specification such as "2", "1,3,5" or "1-5".
// An empty specification (or "-1") dumps all databases and returns nil.
func parseDbs(spec string) ([]uint8, error) {
	if spec == "" || spec == "-1" {
		return nil, nil
	}

	var dbs []uint8
	seen := map[uint8]bool{}

	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("invalid database specification %q", spec)
		}

		first, last, err := parseDBRange(part)
		if err != nil {
			return nil, err
		}

		for db := first; db <= last; db++ {
			if !seen[uint8(db)] {
				seen[uint8(db)] = true
				dbs = append(dbs, uint8(db))
			}
		}
	}

	return dbs, nil
}

// parseDBRange parses a single "5" or "1-5" database specification.
func parseDBRange(part string) (int64, int64, error) {
	firstStr, lastStr := part, part
	if i := strings.Index(part, "-"); i >= 0 {
		firstStr, lastStr = strings.TrimSpace(part[:i]), strings.TrimSpace(part[i+1:])
	}

	first, err := strconv.ParseInt(firstStr, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid database %q: must be a number or a range", part)
	}
	last, err := strconv.ParseInt(lastStr, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid database %q: must be a number or a range", part)
	}

	if first < 0 || last > 255 || first > last {
		return 0, 0, fmt.Errorf("invalid database %q: numbers must be between 0 and 255 and ranges must be ascending", part)
	}

	return first, last, nil
}
