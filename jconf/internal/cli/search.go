package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
)

// newSearchCmd searches the instance by CQL or by plain words.
func newSearchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "search the instance by CQL or by plain words",
		Args:  usageArgs(cobra.MinimumNArgs(1)),
		RunE:  runSearch,
	}
	limitFlags(cmd)
	cmd.Flags().Bool("cql", false, "send the query as CQL instead of a text match")
	return cmd
}

// runSearch prints one line per hit, or the same hits as JSON.
func runSearch(cmd *cobra.Command, args []string) error {
	client, err := newClient(cmd)
	if err != nil {
		return err
	}
	limit, all := paging(cmd)
	cql, _ := cmd.Flags().GetBool("cql")
	slice, err := client.Search(cmd.Context(), strings.Join(args, " "), cql, limit, all)
	if err != nil {
		return err
	}
	noteMore(cmd, slice)
	return emitModels(cmd, searchText(slice.Items), searchFields(slice.Items), optionsOf(cmd))
}

// searchText is the contract hit line: id, space, quoted title and link.
func searchText(items []confluence.Page) string {
	lines := make([]string, len(items))
	for i, hit := range items {
		lines[i] = fmt.Sprintf("id=%s space=%s title=%q %s", hit.ID, hit.Space, hit.Title, hit.URL)
	}
	return strings.Join(lines, "\n")
}

// searchFields is the JSON shape of the same hits.
func searchFields(items []confluence.Page) []map[string]any {
	fields := make([]map[string]any, len(items))
	for i, hit := range items {
		fields[i] = map[string]any{"id": hit.ID, "space": hit.Space, "title": hit.Title, "url": hit.URL}
	}
	return fields
}
