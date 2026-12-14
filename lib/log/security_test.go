package log_test

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestDataScrubsBeforeTruncation(t *testing.T) {
	errs.ResetSecrets()
	t.Cleanup(errs.ResetSecrets)
	const secret = "boundary-secret-canary"
	errs.Register(secret)
	var buf bytes.Buffer
	body := strings.Repeat("x", log.DataLimit-10) + secret + strings.Repeat("y", 20)
	log.New(&buf, "tool", log.LevelTrace).Data("payload", []byte(body))
	got := buf.String()
	if strings.Contains(got, secret[:10]) || !strings.Contains(got, "********") {
		t.Fatalf("boundary secret was not scrubbed: %q", got)
	}
	if !strings.HasPrefix(got, "tool: trace: payload (") || !strings.HasSuffix(got, "...\n") {
		t.Fatalf("trace event or cap lost: %q", got)
	}
}

func TestLoggerCopiesSerializeWrites(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := log.New(&buf, "tool", log.LevelTrace)
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			workerLog := logger.WithColor(log.ColorNever).Raise(log.LevelTrace)
			for range 100 {
				workerLog.Debugf("event")
			}
		})
	}
	workers.Wait()
	if got := strings.Count(buf.String(), "tool: debug: event\n"); got != 800 {
		t.Fatalf("event count = %d, want 800", got)
	}
}
