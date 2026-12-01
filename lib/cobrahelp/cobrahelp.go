// Package cobrahelp holds the shell-completion helpers the CLIs share.
package cobrahelp

import "github.com/spf13/cobra"

// NoFileComp stops the shell from offering paths where only our values make sense.
const NoFileComp = cobra.ShellCompDirectiveNoFileComp

// CompleteFlag wires a flag's value completion; only a flag name the caller just
// declared can fail here.
func CompleteFlag(cmd *cobra.Command, name string, fn cobra.CompletionFunc) {
	_ = cmd.RegisterFlagCompletionFunc(name, fn)
}
