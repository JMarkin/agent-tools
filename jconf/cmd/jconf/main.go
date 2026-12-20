// Command jconf is an agent-facing CLI; rename it with `make rename NAME=<name>`.
package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/cli"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

func main() {
	if upgrade.CheckRequest(os.Args[1:]) {
		return
	}
	os.Exit(cli.Execute())
}
