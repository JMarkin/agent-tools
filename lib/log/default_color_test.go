package log

import (
	"os"
	"testing"
)

func TestDefaultLoggerNeverInfersTerminalColor(t *testing.T) {
	file, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	logger := New(file, "tool", LevelWarn)
	if logger.ansi() {
		t.Fatal("default logger enabled ANSI without an explicit color contract")
	}
	if !logger.WithColor(ColorAlways).ansi() {
		t.Fatal("explicit color mode was ignored")
	}
}
