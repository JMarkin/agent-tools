package driver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestStatementLoggingKeepsSQLPrivate(t *testing.T) {
	stdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	t.Cleanup(func() {
		os.Stdout = stdout
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
		output, err := io.ReadAll(reader)
		if err != nil {
			t.Error(err)
		}
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
		if len(output) != 0 {
			t.Errorf("logging changed stdout: %q", output)
		}
	})
	const query = "SELECT 'private-sql-literal-canary-017' FROM private_table_canary_017"
	for _, level := range []liblog.Level{liblog.DefaultLevel, liblog.LevelDebug, liblog.LevelTrace} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/failed=%t", level, failed), func(t *testing.T) {
				var logs bytes.Buffer
				var err error
				if failed {
					err = errors.New("private-driver-error-canary-017")
				}
				logStmt(liblog.New(&logs, "jmdb", level), "query", query, 3, time.Now(), err)
				output := logs.String()
				for _, canary := range []string{"SELECT", "private-sql-literal-canary-017", "private_table_canary_017", "private-driver-error-canary-017"} {
					if strings.Contains(output, canary) {
						t.Fatalf("private data in log: %s", output)
					}
				}
				if level == liblog.DefaultLevel && output != "" {
					t.Fatalf("default log: %s", output)
				}
				if level >= liblog.LevelDebug {
					want := "debug: query 3 rows in "
					if failed {
						want = "debug: query failed in "
					}
					if !strings.Contains(output, want) {
						t.Fatalf("missing outcome: %s", output)
					}
				}
				if level == liblog.LevelTrace && !strings.Contains(output, fmt.Sprintf("trace: sql: bytes=%d", len(query))) {
					t.Fatalf("missing trace metadata: %s", output)
				}
			})
		}
	}
}
