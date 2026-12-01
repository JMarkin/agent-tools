// Command jmdb is a database CLI for AI agents.
package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
