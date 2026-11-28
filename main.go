package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"sync"

	"github.com/daixijun/redis-dump-go/pkg/config"
	"github.com/daixijun/redis-dump-go/pkg/redisdump"
)

// version is injected at build time with -ldflags "-X main.version=...".
// It stays "dev" for local builds.
var version = "dev"

type progressLogger struct {
	stats map[uint8]int
}

func newProgressLogger() *progressLogger {
	return &progressLogger{
		stats: map[uint8]int{},
	}
}

func (p *progressLogger) drawProgress(to io.Writer, db uint8, nDumped int) {
	if _, ok := p.stats[db]; !ok && len(p.stats) > 0 {
		// We switched database, write to a new line
		fmt.Fprintf(to, "\n")
	}

	p.stats[db] = nDumped
	if nDumped == 0 {
		return
	}

	fmt.Fprintf(to, "\rDatabase %d: %d element dumped", db, nDumped)
}

func realMain() int {
	var err error

	c, outBuf, err := config.FromFlags(os.Args[0], os.Args[1:])
	if outBuf != "" {
		out := os.Stderr
		errCode := 1
		if c.Help {
			out = os.Stdout
			errCode = 0
		}
		fmt.Fprintln(out, outBuf)
		return errCode
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed parsing command line: %s\n", err.Error())
		return 1
	}
	if c.Version {
		fmt.Fprintln(os.Stdout, version)
		return 0
	}

	var tlshandler *redisdump.TlsHandler = nil
	if c.Tls == true {
		tlshandler, err = redisdump.NewTlsHandler(c.CaCert, c.Cert, c.Key, c.Insecure)
		if err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			return 1
		}
	}

	var serializer func([]string) string
	switch c.Output {
	case "resp":
		serializer = redisdump.RESPSerializer

	case "commands":
		serializer = redisdump.RedisCmdSerializer

	default:
		fmt.Fprintln(os.Stderr, "Failed parsing parameter flag: can only be resp or commands")
		return 1
	}

	redisPassword := os.Getenv("REDISDUMPGO_AUTH")

	progressNotifs := make(chan redisdump.ProgressNotification)
	var wg sync.WaitGroup
	wg.Add(1)

	defer func() {
		close(progressNotifs)
		wg.Wait()
		if !(c.Silent) {
			fmt.Fprint(os.Stderr, "\n")
		}
	}()

	pl := newProgressLogger()
	go func() {
		for n := range progressNotifs {
			if !(c.Silent) {
				pl.drawProgress(os.Stderr, n.Db, n.Done)
			}
		}
		wg.Done()
	}()

	var outFile *os.File
	outWriter := io.Writer(os.Stdout)
	if c.Out != "" {
		outFile, err = os.Create(c.Out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed creating output file: %s\n", err.Error())
			return 1
		}
		defer outFile.Close()
		outWriter = outFile
	}
	bufferedOut := bufio.NewWriter(outWriter)
	defer bufferedOut.Flush()

	logger := log.New(bufferedOut, "", 0)

	s := redisdump.Host{
		Host:       c.Host,
		Port:       c.Port,
		Username:   c.Username,
		Password:   redisPassword,
		TlsHandler: tlshandler,
	}

	if err = redisdump.DumpServer(context.Background(), s, c.Dbs, c.Filter, c.NWorkers, c.WithTTL, c.BatchSize, c.Noscan, c.Silent, logger, serializer, progressNotifs); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		return 1
	}

	if err = bufferedOut.Flush(); err != nil {
		fmt.Fprintf(os.Stderr, "failed writing to output: %s\n", err.Error())
		return 1
	}

	return 0
}

func main() {
	os.Exit(realMain())
}
