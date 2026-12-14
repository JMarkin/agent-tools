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

// The documented exit codes; the numbers live in lib/errs. A batch returns 0
// only when every task passed.
const (
	OK         Code = liberrs.OK
	Failure    Code = liberrs.Failure
	Usage      Code = liberrs.Usage
	Config     Code = liberrs.Config
	NotFound   Code = liberrs.NotFound
	Auth       Code = liberrs.Auth
	Busy       Code = liberrs.Busy
	Network    Code = liberrs.Network
	Blocked    Code = liberrs.Blocked
	Unreadable Code = liberrs.Unreadable
	CacheMiss  Code = liberrs.CacheMiss
)

// The upstream code jget now reaches: a secret store that did not answer is a
// connection failure, reported as 13 like every other upstream failure.
const Upstream Code = liberrs.Upstream

var (
	Register = liberrs.Register
	Scrub    = liberrs.Scrub
)
