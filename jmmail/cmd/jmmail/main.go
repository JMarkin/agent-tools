package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cli"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

func main() {
	if upgrade.CheckRequest(os.Args[1:]) {
		return
	}
	os.Exit(cli.Execute())
}
