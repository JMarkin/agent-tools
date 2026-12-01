package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
)

// newLabelCmd groups the label commands.
func newLabelCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "label",
		Short: "read and add page labels",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.New(errs.Usage, "no label subcommand")
		},
	}
	cmd.AddCommand(newLabelListCmd(), newLabelAddCmd())
	return cmd
}

// newLabelListCmd prints the labels of one page.
func newLabelListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <ref|--space K --title T>",
		Short: "list a page's labels",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runLabelList,
	}
	refFlags(cmd)
	return cmd
}

// runLabelList prints one label name per line, or the same labels as JSON.
func runLabelList(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	labels, err := client.Labels(cmd.Context(), page.ID)
	if err != nil {
		return err
	}
	return emitModels(cmd, labelText(labels), labels, optionsOf(cmd))
}

// newLabelAddCmd adds one global label and reports the list the page then holds.
func newLabelAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <ref|--space K --title T> NAME",
		Short: "add one label to a page",
		Long: "Add one global label and print the page's full label list. With --space and " +
			"--title the only argument is the label name.",
		Args: usageArgs(cobra.RangeArgs(1, 2)),
		RunE: runLabelAdd,
	}
	refFlags(cmd)
	dryRunFlag(cmd)
	return cmd
}

// runLabelAdd posts the label, or previews the POST, and reports the resulting list.
func runLabelAdd(cmd *cobra.Command, args []string) error {
	ref, name, err := labelAddArgs(cmd, args)
	if err != nil {
		return err
	}
	page, client, err := resolveWrite(cmd, ref)
	if err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.AddLabelDry(cmd.Context(), page.ID, name)
	})
	if previewed || err != nil {
		return err
	}
	labels, err := client.AddLabel(cmd.Context(), page.ID, name)
	if err != nil {
		return err
	}
	return emitModels(cmd, labelText(labels), labels, optionsOf(cmd))
}

// labelAddArgs splits the page reference from the label name; a title lookup leaves one argument.
func labelAddArgs(cmd *cobra.Command, args []string) (pageref.Ref, string, error) {
	space, _ := cmd.Flags().GetString("space")
	title, _ := cmd.Flags().GetString("title")
	if strings.TrimSpace(space) != "" || strings.TrimSpace(title) != "" {
		if len(args) != 1 {
			return pageref.Ref{}, "", errs.New(errs.Usage, "pass only the label name after a title lookup").
				WithHint("with --space and --title the single argument is the label")
		}
		ref, err := referenceOf(cmd, nil)
		return ref, strings.TrimSpace(args[0]), err
	}
	if len(args) != 2 {
		return pageref.Ref{}, "", errs.New(errs.Usage, "no label name given").
			WithHint("pass a page reference and the label name, or --space with --title and the name")
	}
	ref, err := pageref.Parse(args[0])
	if err != nil {
		return pageref.Ref{}, "", err
	}
	return ref, strings.TrimSpace(args[1]), nil
}

// labelText prints one label name per line, as the contract shows.
func labelText(labels []confluence.Label) string {
	lines := make([]string, len(labels))
	for i, label := range labels {
		lines[i] = label.Name
	}
	return strings.Join(lines, "\n")
}
