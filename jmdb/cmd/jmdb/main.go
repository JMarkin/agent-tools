// Command jmdb is a database CLI for AI agents.
package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/cli"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

func main() {
	if upgrade.CheckRequest(os.Args[1:]) {
		return
	}
	os.Exit(cli.Execute())
}
