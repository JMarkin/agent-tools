// Command jget turns a URL into agent-ready markdown.
package main

import (
	"os"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cli"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

func main() {
	if upgrade.CheckRequest(os.Args[1:]) {
		return
	}
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
