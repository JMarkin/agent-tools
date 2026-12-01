package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
