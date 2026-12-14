package log_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestFromCountLevels(t *testing.T) {
	t.Parallel()
	tests := []struct {
		count int
		want  []string
		drop  []string
	}{
		{0, []string{"warn", "error"}, []string{"info", "debug", "trace"}},
		{1, []string{"info", "warn", "error"}, []string{"debug", "trace"}},
		{2, []string{"info", "debug"}, []string{"trace"}},
		{3, []string{"debug", "trace"}, nil},
		{7, []string{"trace"}, nil},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		l := log.FromCount(&buf, "tool", tt.count)
		l.Infof("i")
		l.Debugf("d")
		l.Tracef("t")
		l.Warnf("w")
		l.Errorf("e")
		for _, keep := range tt.want {
			if !strings.Contains(buf.String(), "tool: "+keep+":") {
				t.Fatalf("count %d dropped %q:\n%s", tt.count, keep, buf.String())
			}
		}
		for _, gone := range tt.drop {
			if strings.Contains(buf.String(), "tool: "+gone+":") {
				t.Fatalf("count %d kept %q:\n%s", tt.count, gone, buf.String())
			}
		}
	}
}

func TestLineFormatAndScrub(t *testing.T) {
	t.Parallel()
	errs.ResetSecrets()
	t.Cleanup(errs.ResetSecrets)
	errs.Register("s3cr3t-token")
	var buf bytes.Buffer
	l := log.New(&buf, "jmdb", log.LevelTrace)
	l.Infof("connect with %s", "s3cr3t-token")
	l.Debugf("retry %d", 2)
	l.Data("body", []byte("auth=s3cr3t-token"))
	got := buf.String()
	if strings.Contains(got, "s3cr3t-token") {
		t.Fatalf("secret leaked:\n%s", got)
	}
	want := "jmdb: info: connect with ********\n" +
		"jmdb: debug: retry 2\n" +
		"jmdb: trace: body (17 bytes): auth=********\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDataCapsLongPayload(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log.New(&buf, "t", log.LevelTrace).Data("body", bytes.Repeat([]byte("a"), log.DataLimit+10))
	if !strings.HasSuffix(buf.String(), "...\n") {
		t.Fatalf("excerpt not capped:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "(2058 bytes)") {
		t.Fatalf("byte count lost:\n%s", buf.String())
	}
}

func TestZeroLoggerIsSilent(t *testing.T) {
	t.Parallel()
	var zero log.Logger
	zero.Errorf("boom")
	zero.Data("body", []byte("x"))
	if zero.Enabled(log.LevelError) {
		t.Fatal("zero logger claims to be enabled")
	}
}

func TestRaiseAndColor(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	l := log.FromCount(&buf, "jget", 0).Raise(log.LevelInfo).WithColor(log.ColorAlways)
	l.Infof("ok")
	l.Warnf("careful")
	want := "jget: info: ok\njget: \x1b[33mwarn\x1b[0m: careful\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBindFlagCounts(t *testing.T) {
	t.Parallel()
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	count := log.BindFlag(fs)
	for _, args := range [][]string{
		{"-v"},
		{"--verbose"},
	} {
		*count = 0
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		if *count != 1 {
			t.Fatalf("%v count = %d, want 1", args, *count)
		}
	}
	*count = 0
	if err := fs.Parse([]string{"-vvv"}); err != nil {
		t.Fatal(err)
	}
	if *count != 3 {
		t.Fatalf("-vvv count = %d, want 3", *count)
	}
}
