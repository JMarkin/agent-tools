// Package errs holds jget's exit-code table; the machinery lives in lib/errs.
package errs

import liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"

// Code is a process exit code from the documented set in contracts/cli.md.
type Code = liberrs.Code
type Error = liberrs.Error

var (
	New    = liberrs.New
	Wrap   = liberrs.Wrap
	CodeOf = liberrs.CodeOf
)

// The documented exit codes. A batch returns 0 only when every task passed.
const (
	OK         Code = 0
	Failure    Code = 1
	Usage      Code = 2
	Network    Code = 3
	Blocked    Code = 4
	Unreadable Code = 5
	CacheMiss  Code = 6
)
