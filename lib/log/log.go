// Package log is the stderr logger the tools share: one line per event,
// level-gated, scrubbed, and quiet below warn unless -v asks for more.
package log

import (
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/spf13/pflag"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// Level is the detail a line carries; a Logger prints levels at or below its own.
type Level int

const (
	LevelError Level = iota
	LevelWarn
	LevelInfo
	LevelDebug
	LevelTrace
)

// DefaultLevel keeps errors and warnings visible and drops the rest.
const DefaultLevel = LevelWarn

// DataLimit caps the payload excerpt a trace line carries.
const DataLimit = 2 << 10

var levelWord = [...]string{"error", "warn", "info", "debug", "trace"}

// Color is a resolved --color value; it only ever affects the level word.
type Color int

const (
	ColorAuto Color = iota
	ColorAlways
	ColorNever
)

var levelSGR = map[Level]string{LevelError: "31", LevelWarn: "33"}

// ParseColor maps the contract's --color values; an unknown value means auto.
func ParseColor(v string) Color {
	switch v {
	case "always":
		return ColorAlways
	case "never":
		return ColorNever
	default:
		return ColorAuto
	}
}

// Logger writes one line per event to w. The zero Logger drops everything.
type Logger struct {
	w     io.Writer
	tool  string
	level Level
	color Color
	mu    *sync.Mutex
}

// New builds a logger printing levels at or below level.
func New(w io.Writer, tool string, level Level) Logger {
	return Logger{w: w, tool: tool, level: level, color: ColorNever, mu: new(sync.Mutex)}
}

// FromCount maps the repeatable -v flag: 0 warn, 1 info, 2 debug, 3+ trace.
func FromCount(w io.Writer, tool string, n int) Logger {
	switch {
	case n >= 3:
		return New(w, tool, LevelTrace)
	case n == 2:
		return New(w, tool, LevelDebug)
	case n == 1:
		return New(w, tool, LevelInfo)
	}
	return New(w, tool, DefaultLevel)
}

// BindFlag declares the global -v/--verbose count on a command's flags and
// returns the counter the root reads after parsing.
func BindFlag(fs *pflag.FlagSet) *int {
	n := new(int)
	fs.CountVarP(n, "verbose", "v", "log more to stderr: -v info, -vv debug, -vvv trace")
	return n
}

// WithColor returns a copy rendering error and warn level words in ANSI.
func (l Logger) WithColor(c Color) Logger {
	l.color = c
	return l
}

// Raise returns a copy printing at least level, so a config switch can add detail.
func (l Logger) Raise(level Level) Logger {
	if level > l.level {
		l.level = level
	}
	return l
}

// Enabled reports whether a line at level would print.
func (l Logger) Enabled(level Level) bool {
	return l.w != nil && level <= l.level
}

func (l Logger) logf(level Level, format string, args ...any) {
	if !l.Enabled(level) {
		return
	}
	word := levelWord[level]
	if sgr, ok := levelSGR[level]; ok && l.ansi() {
		word = "\x1b[" + sgr + "m" + word + "\x1b[0m"
	}
	line := l.tool + ": " + word + ": " + errs.Scrub(fmt.Sprintf(format, args...)) + "\n"
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = io.WriteString(l.w, line)
}

// Errorf logs an event that also stops the command or loses data.
func (l Logger) Errorf(format string, args ...any) { l.logf(LevelError, format, args...) }

// Warnf logs a degradation: a fallback, an ignored file, a failed side read.
func (l Logger) Warnf(format string, args ...any) { l.logf(LevelWarn, format, args...) }

// Infof logs what the run does at a coarse level: targets, cache hits, engines.
func (l Logger) Infof(format string, args ...any) { l.logf(LevelInfo, format, args...) }

// Debugf logs decisions, retries, timings and counts.
func (l Logger) Debugf(format string, args ...any) { l.logf(LevelDebug, format, args...) }

// Tracef logs transport detail; callers pass only scrubbed-safe values.
func (l Logger) Tracef(format string, args ...any) { l.logf(LevelTrace, format, args...) }

// Data logs a payload excerpt at trace, scrubbed and capped at DataLimit.
func (l Logger) Data(name string, body []byte) {
	if !l.Enabled(LevelTrace) {
		return
	}
	excerpt := errs.Scrub(string(body))
	capped := ""
	if len(excerpt) > DataLimit {
		excerpt, capped = excerpt[:DataLimit], "..."
	}
	l.logf(LevelTrace, "%s (%d bytes): %s%s", name, len(body), excerpt, capped)
}

// ansi reports whether the color mode allows ANSI on this stream.
func (l Logger) ansi() bool {
	if l.color != ColorAuto {
		return l.color == ColorAlways
	}
	f, ok := l.w.(*os.File)
	if !ok {
		return false
	}
	// A char device is close enough to a terminal and keeps the build cgo-free.
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
