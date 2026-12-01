// Command jconf is an agent-facing CLI; rename it with `make rename NAME=<name>`.
package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
