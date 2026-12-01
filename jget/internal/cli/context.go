package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// defaultConcurrency is the documented batch default.
const defaultConcurrency = 4

// contextCmd fetches several URLs into one markdown document.
func (a *app) contextCmd() *cobra.Command {
	var concurrency int
	cmd := &cobra.Command{
		Use:               "context <url>...",
		Short:             "Fetch several URLs into one document",
		Args:              atLeastOne("context"),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			return a.runContext(cmd.Context(), args, concurrency)
		}),
	}
	cmd.Flags().IntVar(&concurrency, "concurrency", defaultConcurrency, "pages fetched in parallel")
	return cmd
}

// pageResult is one page of a batch.
type pageResult struct {
	url  string
	res  fetch.Result
	code int
	fail string
}

// runContext fetches every URL and renders one document.
func (a *app) runContext(ctx context.Context, urls []string, concurrency int) error {
	if concurrency < 1 {
		concurrency = defaultConcurrency
	}
	f, err := a.newFetcher()
	if err != nil {
		return err
	}
	perPage := 0
	if a.cfg.MaxTokens > 0 {
		perPage = max(1, a.cfg.MaxTokens/len(urls))
	}
	results := a.fetchAll(ctx, f, urls, concurrency, perPage)
	return a.renderBatch(results)
}

// fetchAll runs the batch with a bounded number of workers.
func (a *app) fetchAll(ctx context.Context, f *fetch.Fetcher, urls []string, concurrency, perPage int) []pageResult {
	results := make([]pageResult, len(urls))
	slots := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, rawURL := range urls {
		wg.Add(1)
		go func(i int, rawURL string) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			res, _, err := a.fetchOne(ctx, f, rawURL, &fetchOptions{method: http.MethodGet, focus: a.cfg.Focus}, perPage)
			results[i] = pageResult{url: rawURL, res: res}
			if err != nil {
				results[i].code = int(errs.CodeOf(err))
				results[i].fail = err.Error()
			}
		}(i, rawURL)
	}
	wg.Wait()
	return results
}

// renderBatch writes the batch in the configured format.
func (a *app) renderBatch(results []pageResult) error {
	if err := a.writeBatch(results); err != nil {
		return err
	}
	failed := 0
	for _, r := range results {
		if r.fail != "" {
			failed++
		}
	}
	if failed > 0 {
		return errs.New(errs.Failure, "%d of %d pages failed", failed, len(results))
	}
	return nil
}

// writeBatch renders successes and failures in the configured format.
func (a *app) writeBatch(results []pageResult) error {
	switch a.cfg.Format {
	case "json":
		envs := make([]output.Envelope, 0, len(results))
		for _, r := range results {
			if r.fail == "" {
				envs = append(envs, r.res.Envelope)
			}
		}
		return a.writeJSON(envs)
	case "jsonl":
		return a.writeBatchLines(results)
	default:
		return a.writeBatchMarkdown(results)
	}
}

// writeBatchMarkdown renders one section per page.
func (a *app) writeBatchMarkdown(results []pageResult) error {
	var b strings.Builder
	for _, r := range results {
		if r.fail != "" {
			fmt.Fprintf(&b, "## %s\n\n[fetch failed: %s]\n\n", r.url, r.fail)
			continue
		}
		title := r.res.Envelope.Title
		if title == "" {
			title = r.url
		}
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", title, strings.TrimRight(r.res.Envelope.Markdown, "\n"))
	}
	return a.writeString(b.String())
}

// writeBatchLines writes one JSON line per task, failures included.
func (a *app) writeBatchLines(results []pageResult) error {
	for _, r := range results {
		var payload any = r.res.Envelope
		if r.fail != "" {
			payload = output.ErrorEnvelope{Schema: output.Schema, URL: r.url, Error: r.fail, Code: r.code}
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return errs.Wrap(errs.Failure, err, "encode output")
		}
		if _, err := a.out.Write(append(encoded, '\n')); err != nil {
			return errs.Wrap(errs.Failure, err, "write output")
		}
	}
	return nil
}

// submitCmd sends a non-GET request and renders the response.
func (a *app) submitCmd() *cobra.Command {
	o := &fetchOptions{method: http.MethodPost}
	cmd := &cobra.Command{
		Use:               "submit <url>",
		Short:             "Send a POST, PUT or PATCH and render the response",
		Args:              exactlyOne("submit"),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			if _, ok := localPath(args[0]); ok && args[0] != "-" {
				return errs.New(errs.Usage, "submit needs a URL, not a local path")
			}
			return a.doFetch(cmd.Context(), args[0], o)
		}),
	}
	f := cmd.Flags()
	f.StringVarP(&o.out, "output", "o", "", "write the payload to a file instead of stdout")
	f.StringVar(&o.method, "method", http.MethodPost, "request method")
	f.StringVar(&o.data, "data", "", "raw request body")
	f.StringArrayVar(&o.form, "form", nil, "form field as k=v, repeatable")
	f.StringArrayVar(&o.multipart, "multipart", nil, "multipart field as k=v, repeatable")
	f.StringArrayVar(&o.headers, "header", nil, "explicit header, repeatable")
	f.StringArrayVar(&o.cookies, "cookie", nil, "explicit cookie as k=v, repeatable")
	f.BoolVar(&o.readability, "readability", false, "force article extraction")
	f.BoolVar(&o.rawHTML, "raw-html", false, "skip markdown conversion")
	f.StringVar(&o.focus, "focus", "", "keep only the blocks that answer this query")
	return cmd
}

// atLeastOne requires at least one positional argument.
func atLeastOne(name string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) == 0 {
			return errs.New(errs.Usage, "%s needs at least one URL", name)
		}
		return nil
	}
}
