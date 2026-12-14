package fetch

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func privateLogURL(t *testing.T, origin, path string) string {
	t.Helper()
	u, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("unregistered-user", "unregistered-password")
	u.Path = path
	u.RawQuery = "access_token=unregistered-query"
	u.Fragment = "unregistered-fragment"
	return u.String()
}

func checkURLLogs(t *testing.T, got string, events ...string) {
	t.Helper()
	for _, secret := range []string{"unregistered-user", "unregistered-password", "unregistered-query", "unregistered-fragment", "private-path", "unregistered-browser-error"} {
		if strings.Contains(got, secret) {
			t.Fatalf("private URL data in logs: %s", got)
		}
	}
	for _, event := range events {
		if !strings.Contains(got, event) {
			t.Fatalf("missing %q: %s", event, got)
		}
	}
}

func TestURLLoggingFetchPipeline(t *testing.T) {
	for _, scenario := range []string{"static", "browser-success", "browser-failure"} {
		t.Run(scenario, func(t *testing.T) {
			body := articleHTML
			browser := &fakeBrowser{html: articleHTML}
			if scenario != "static" {
				body = shellHTML
			}
			if scenario == "browser-failure" {
				browser.err = errors.New("unregistered-browser-error")
			}
			srv := server(t, "text/html", body)
			f := fetcher(t, browser)
			f.Archive = archive.New(t.TempDir())
			var logs bytes.Buffer
			f.Log = liblog.New(&logs, "jget", liblog.LevelTrace)
			target := privateLogURL(t, srv.URL, "/private-path")
			if _, err := f.Fetch(context.Background(), Options{URL: target}); err != nil {
				t.Fatal(err)
			}
			checkURLLogs(t, logs.String(), "info: cache plan ", "for "+srv.URL, "debug: extract "+srv.URL+": class=", "debug: store "+srv.URL+" mode=")
			switch scenario {
			case "browser-success":
				checkURLLogs(t, logs.String(), "info: browser escalation for "+srv.URL+" (class=", "info: browser render for "+srv.URL+" improved class to ")
			case "browser-failure":
				checkURLLogs(t, logs.String(), "info: browser escalation for "+srv.URL, "debug: browser render for "+srv.URL+" failed: *errors.errorString")
			}
		})
	}
}

func TestURLLoggingCodeHostClaim(t *testing.T) {
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "none", &forgejoState{refuse: 403})
	var logs bytes.Buffer
	f.Log = liblog.New(&logs, "jget", liblog.LevelTrace)
	target := privateLogURL(t, srv.URL, "/owner/private-path/src/branch/main/file.md")
	parsed, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	// Code-host parsers reject userinfo before they claim a repository URL.
	parsed.User = nil
	_, err = f.Fetch(context.Background(), Options{URL: parsed.String(), CodeHosts: []Entry{entry}})
	if err == nil {
		t.Fatal("expected fixture refusal")
	}
	checkURLLogs(t, logs.String(), "debug: code host forgejo claims "+srv.URL)
}
