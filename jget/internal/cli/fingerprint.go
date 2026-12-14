package cli

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/html"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/guard"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

// fingerprintCmd prints generated browser profiles.
func (a *app) fingerprintCmd() *cobra.Command {
	var (
		count       int
		browserName string
	)
	cmd := &cobra.Command{
		Use:   "fingerprint",
		Short: "Print generated browser profiles",
		Args:  noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			profiles, err := fingerprint.Generate(browserName, count)
			if err != nil {
				return errs.Wrap(errs.Usage, err, "%s", err)
			}
			if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
				return a.writeJSON(profiles)
			}
			var b strings.Builder
			for _, p := range profiles {
				fmt.Fprintf(&b, "## %s %d\n\n```\nUser-Agent: %s\n", p.Browser, p.Version, p.UserAgent)
				for _, h := range p.Headers {
					fmt.Fprintf(&b, "%s: %s\n", h.Name, h.Value)
				}
				b.WriteString("```\n\n")
			}
			return a.writeString(b.String())
		}),
	}
	cmd.Flags().IntVar(&count, "count", 1, "how many profiles to print")
	cmd.Flags().StringVar(&browserName, "browser", fingerprint.BrowserChrome, "chrome, firefox, safari or edge")
	return cmd
}

// browserCmd forces the browser rung and skips the archive.
func (a *app) browserCmd() *cobra.Command {
	o := &fetchOptions{}
	cmd := &cobra.Command{
		Use:               "browser <url>",
		Short:             "Render one URL in a real browser",
		Args:              exactlyOne("browser"),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			return a.doBrowser(cmd.Root().Context(), args[0], o)
		}),
	}
	f := cmd.Flags()
	f.StringVarP(&o.out, "output", "o", "", "write the payload to a file instead of stdout")
	f.BoolVar(&o.readability, "readability", false, "force article extraction")
	f.StringVar(&o.focus, "focus", "", "keep only the blocks that answer this query")
	return cmd
}

func (a *app) forcedBrowser() (fetch.Browser, error) {
	if a.forcedBrowserFactory != nil {
		return a.forcedBrowserFactory()
	}
	return a.browser()
}

// doBrowser renders the page and extracts it without consulting the archive.
func (a *app) doBrowser(ctx context.Context, rawURL string, o *fetchOptions) error {
	_, cookies, _, err := a.credentials(ctx, rawURL, o)
	if err != nil {
		return err
	}
	renderer, err := a.forcedBrowser()
	if err != nil {
		return errs.Wrap(errs.Usage, err, "no browser available").
			WithHint("pass --cdp-url, --browser-path, or build the engine artifact")
	}
	rendered, err := renderer.Render(ctx, rawURL, a.renderCookies(cookies))
	if err != nil {
		return err
	}
	if line, ok := fetch.EngineError(rendered); ok {
		// A forced render must not hand the engine's own error to the caller.
		return errs.New(errs.Unreadable, "engine returned an error page: %s", line).
			WithHint("retry, or pass --cdp-url/--browser-path to use another renderer")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return errs.Wrap(errs.Usage, err, "bad URL %q", rawURL)
	}
	doc, err := html.Convert(rendered, html.Options{BaseURL: parsed, Readability: o.readability, Focus: o.focus})
	if err != nil {
		return err
	}
	scanned, err := guard.Scan(rendered, doc.Markdown, a.cfg.GuardAction)
	if err != nil {
		return err
	}
	env := output.Envelope{
		Schema:       output.Schema,
		URL:          rawURL,
		FinalURL:     rawURL,
		Status:       200,
		ContentType:  "text/html",
		ResolvedMode: output.ModeBrowser,
		Provider:     "generic",
		Title:        doc.Title,
		Markdown:     scanned.Markdown,
		Tokens:       textcap.Tokens(scanned.Markdown),
		Guard:        &scanned.Report,
		Warnings:     doc.Warnings,
		FetchedAt:    time.Now().UTC().Truncate(time.Millisecond),
	}
	if doc.Classification != "" {
		env.Classification = doc.Classification
	} else {
		env.Classification = "content"
	}
	if a.cfg.MaxTokens > 0 {
		env.Markdown, env.Truncated = output.Truncate(env.Markdown, a.cfg.MaxTokens)
		env.Tokens = textcap.Tokens(env.Markdown)
	}
	return a.render(env, o.out)
}
