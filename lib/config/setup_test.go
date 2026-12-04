package config

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// reply is one scripted answer plus whether the wizard must read it hidden.
type reply struct {
	text   string
	hidden bool
}

// script swaps the terminal for a console that answers from replies in order and
// prints its labels through the writer RunSetup was given, so no test needs a
// real terminal.
func script(t *testing.T, replies ...reply) *int {
	t.Helper()
	asked := 0
	next := func(hidden bool) func() (string, error) {
		return func() (string, error) {
			if asked >= len(replies) {
				t.Fatalf("prompt %d: no scripted answer left", asked+1)
			}
			if replies[asked].hidden != hidden {
				t.Errorf("prompt %d: hidden = %v, want %v", asked+1, hidden, replies[asked].hidden)
			}
			text := replies[asked].text
			asked++
			return text, nil
		}
	}
	previous := OpenConsole
	OpenConsole = func(w io.Writer) (*Console, error) {
		return &Console{out: w, Line: next(false), Hide: next(true)}, nil
	}
	t.Cleanup(func() { OpenConsole = previous })
	return &asked
}

// noConsole makes the terminal unavailable, as under a redirect or in a cron job.
func noConsole(t *testing.T) {
	t.Helper()
	previous := OpenConsole
	OpenConsole = func(io.Writer) (*Console, error) { return nil, errors.New("/dev/tty is not a terminal") }
	t.Cleanup(func() { OpenConsole = previous })
}

// setupPath is a destination whose parent directory does not exist yet.
func setupPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "sub", "config.toml")
}

// staticBuild returns a fixed body and a getter for the answers the wizard
// collected.
func staticBuild(body string) (build SetupBuild, answers func() map[string]string) {
	var seen map[string]string
	build = func(got map[string]string) ([]byte, []SetupNotice, error) {
		seen = got
		return []byte(body), nil, nil
	}
	answers = func() map[string]string { return seen }
	return build, answers
}

func TestRunSetupAsksEveryFieldInOrderAndWritesOnce(t *testing.T) {
	path := setupPath(t)
	var transcript strings.Builder
	asked := script(t,
		reply{text: "https://wiki.example"},
		reply{text: "s3cr3t", hidden: true},
		reply{text: ""},
	)
	fields := []SetupField{
		{Key: "url", Label: "Confluence URL: ", RetryLabel: "URL must be http(s) with a host: ",
			Validate: func(v string) bool { return strings.HasPrefix(v, "http") }},
		{Key: "token", Label: "Access token (input hidden): ", RetryLabel: "Token: ", Secret: true},
		{Key: "name", Label: "Target name [default]: ", RetryLabel: "Name: ", Default: "default"},
	}
	build, seen := staticBuild("default = \"default\"\n")
	if err := RunSetup(&transcript, path, fields, build); err != nil {
		t.Fatal(err)
	}
	if *asked != len(fields) {
		t.Errorf("asked %d fields, want %d", *asked, len(fields))
	}
	if want := map[string]string{"url": "https://wiki.example", "token": "s3cr3t", "name": "default"}; !equalAnswers(seen(), want) {
		t.Errorf("answers = %v, want %v", seen(), want)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(body); got != "default = \"default\"\n" {
		t.Errorf("file = %q, want the built body", got)
	}
	lines := transcript.String()
	if !strings.Contains(lines, "\nNo config found, creating "+path+"\n\n") {
		t.Errorf("transcript = %q, want the shared header", lines)
	}
	for _, label := range []string{"Confluence URL: ", "Access token (input hidden): ", "Target name [default]: "} {
		if !strings.Contains(lines, label) {
			t.Errorf("transcript = %q, want label %q", lines, label)
		}
	}
	if strings.Contains(lines, "s3cr3t") {
		t.Error("the hidden answer was echoed")
	}
	assertLabelsInOrder(t, lines, "Confluence URL: ", "Access token (input hidden): ", "Target name [default]: ")
}

func TestRunSetupRetriesOnceWithTheRetryLabel(t *testing.T) {
	path := setupPath(t)
	var transcript strings.Builder
	asked := script(t, reply{text: "not a url"}, reply{text: "https://wiki.example"})
	field := SetupField{
		Key:        "url",
		Label:      "Connection URL: ",
		RetryLabel: "URL must be sqlite, a path, postgres or clickhouse: ",
		Validate:   func(v string) bool { return strings.HasPrefix(v, "http") },
	}
	build, seen := staticBuild("url = \"x\"\n")
	if err := RunSetup(&transcript, path, []SetupField{field}, build); err != nil {
		t.Fatal(err)
	}
	if *asked != 2 {
		t.Errorf("asked %d prompts, want the rejected answer and its retry", *asked)
	}
	if seen()["url"] != "https://wiki.example" {
		t.Errorf("answer = %q, want the retried value", seen()["url"])
	}
	assertLabelsInOrder(t, transcript.String(), field.Label, field.RetryLabel)
}

func TestRunSetupCancelsAfterTheSecondInvalidAnswer(t *testing.T) {
	path := setupPath(t)
	var transcript strings.Builder
	script(t, reply{text: "bad"}, reply{text: "also bad"})
	field := SetupField{Key: "url", Label: "URL: ", RetryLabel: "URL again: ",
		Validate: func(string) bool { return false }}
	build, seen := staticBuild("url = \"x\"\n")
	err := RunSetup(&transcript, path, []SetupField{field}, build)
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
	if seen() != nil {
		t.Error("the builder ran after a cancellation")
	}
	assertNothingCreated(t, path)
}

func TestRunSetupCancelsOnAnEmptyRequiredAnswer(t *testing.T) {
	path := setupPath(t)
	var transcript strings.Builder
	script(t, reply{text: "https://wiki.example"}, reply{text: "   ", hidden: true})
	fields := []SetupField{
		{Key: "url", Label: "URL: ", RetryLabel: "URL again: "},
		{Key: "token", Label: "Token: ", RetryLabel: "Token again: ", Secret: true},
	}
	build, _ := staticBuild("x = 1\n")
	err := RunSetup(&transcript, path, fields, build)
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
	assertNothingCreated(t, path)
}

func TestRunSetupRefusesARedirectedTerminal(t *testing.T) {
	path := setupPath(t)
	noConsole(t)
	err := RunSetup(io.Discard, path, []SetupField{{Key: "url", Label: "URL: "}},
		func(map[string]string) ([]byte, []SetupNotice, error) { return nil, nil, nil })
	if err == nil {
		t.Fatal("RunSetup accepted a redirected terminal")
	}
	if !strings.Contains(err.Error(), "no config at "+path) {
		t.Errorf("err = %q, want the diagnostic to name the path", err)
	}
	if got := errs.CodeOf(err); got != errs.Config {
		t.Errorf("code = %d, want %d", got, errs.Config)
	}
	assertNothingCreated(t, path)
}

func TestRunSetupRefusesAnExistingFileAndNamesIt(t *testing.T) {
	path := setupPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("handwritten = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	asked := script(t)
	err := RunSetup(io.Discard, path, []SetupField{{Key: "url", Label: "URL: "}},
		func(map[string]string) ([]byte, []SetupNotice, error) { return []byte("url = \"x\"\n"), nil, nil })
	if err == nil {
		t.Fatal("RunSetup overwrote an existing file")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("err = %q, want the kept path named", err)
	}
	if *asked != 0 {
		t.Errorf("asked %d fields before refusing, want none", *asked)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(body); got != "handwritten = 1\n" {
		t.Errorf("file = %q, want it untouched", got)
	}
}

func TestRunSetupStopsWhenTheBuilderFails(t *testing.T) {
	path := setupPath(t)
	script(t, reply{text: "https://wiki.example"})
	boom := errors.New("cannot render")
	err := RunSetup(io.Discard, path, []SetupField{{Key: "url", Label: "URL: "}},
		func(map[string]string) ([]byte, []SetupNotice, error) { return nil, nil, boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the builder failure", err)
	}
	assertNothingCreated(t, path)
}

func TestRunSetupPrintsEveryNotice(t *testing.T) {
	path := setupPath(t)
	script(t, reply{text: "https://wiki.example"})
	var transcript strings.Builder
	build := func(map[string]string) ([]byte, []SetupNotice, error) {
		return []byte("url = \"x\"\n"), []SetupNotice{
			{Message: "wrote " + path},
			{Message: "token not written", Err: errors.New("is not git-ignored")},
			{Err: errors.New("keyring service unknown")},
		}, nil
	}
	if err := RunSetup(&transcript, path, []SetupField{{Key: "url", Label: "URL: "}}, build); err != nil {
		t.Fatal(err)
	}
	lines := transcript.String()
	for _, want := range []string{"wrote " + path, "token not written: is not git-ignored", "keyring service unknown"} {
		if !strings.Contains(lines, want) {
			t.Errorf("transcript = %q, want notice %q", lines, want)
		}
	}
}

// assertLabelsInOrder checks the prompts appeared in the order the fields have.
func assertLabelsInOrder(t *testing.T, transcript string, labels ...string) {
	t.Helper()
	at := 0
	for _, label := range labels {
		next := strings.Index(transcript[at:], label)
		if next < 0 {
			t.Fatalf("label %q missing or out of order in %q", label, transcript)
		}
		at += next + len(label)
	}
}

// assertNothingCreated checks that a canceled run left neither the file nor its
// directory behind.
func assertNothingCreated(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat %s: %v, want the file absent", path, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat %s: %v, want the directory absent", filepath.Dir(path), err)
	}
}

// equalAnswers compares the collected answers.
func equalAnswers(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for key, value := range want {
		if got[key] != value {
			return false
		}
	}
	return true
}
