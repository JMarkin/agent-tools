package driver

import (
	"errors"
	"strings"
)

const (
	// pgReadOnlySQLState is Postgres' "read-only SQL transaction"; the code is stable, the
	// message is not.
	pgReadOnlySQLState = "25006"
	// chReadOnlyMessage is how clickhouse-go's lib/proto renders server exception 164.
	chReadOnlyMessage = "code: 164"
)

// ReadOnlyViolation reports whether err is the engine refusing a statement because the
// connection is read-only. It only recognizes the engines' own text and SQLSTATE: the
// drivers do not know the alias or the config path, so the caller renders the refusal.
func ReadOnlyViolation(name string, err error) bool {
	if err == nil {
		return false
	}
	switch name {
	case "postgres":
		var state interface{ SQLState() string }
		return errors.As(err, &state) && state.SQLState() == pgReadOnlySQLState
	case "sqlite":
		return strings.Contains(strings.ToLower(err.Error()), "readonly")
	case "clickhouse":
		return strings.Contains(err.Error(), chReadOnlyMessage)
	}
	return false
}
