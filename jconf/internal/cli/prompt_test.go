package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// fakeConsole answers from fixed queues; an exhausted queue answers EOF.
func fakeConsole(lines, secrets []string) *console {
	c := &console{Console: &libconfig.Console{}, out: &bytes.Buffer{}}
	c.Line = func() (string, error) {
		if len(lines) == 0 {
			return "", io.EOF
		}
		next := lines[0]
		lines = lines[1:]
		return next, nil
	}
	c.Hide = func() (string, error) {
		if len(secrets) == 0 {
			return "", io.EOF
		}
		next := secrets[0]
		secrets = secrets[1:]
		return next, nil
	}
	return c
}

func TestAskURL(t *testing.T) {
	cases := []struct {
		name    string
		lines   []string
		want    string
		wantErr bool
	}{
		{"valid", []string{"https://wiki.example.com"}, "https://wiki.example.com", false},
		{"padded", []string{"  https://wiki.example.com  "}, "https://wiki.example.com", false},
		{"retry", []string{"ftp://nope", "https://wiki.example.com"}, "https://wiki.example.com", false},
		{"invalid twice", []string{"nope", "nope"}, "", true},
		{"empty", []string{""}, "", true},
		{"eof", nil, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeConsole(tc.lines, nil)
			got, err := askURL(c)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("url = %q, want %q", got, tc.want)
			}
			if tc.wantErr && err != libconfig.ErrCancelled {
				t.Fatalf("err = %v, want the canceled error", err)
			}
		})
	}
}

func TestAskTokenHidesTheAnswer(t *testing.T) {
	c := fakeConsole(nil, []string{"s3cr3t"})
	token, err := askToken(c)
	if err != nil {
		t.Fatalf("askToken: %v", err)
	}
	if token != "s3cr3t" {
		t.Fatalf("token = %q", token)
	}
	if strings.Contains(c.out.(*bytes.Buffer).String(), "s3cr3t") {
		t.Fatal("the secret was echoed to the terminal")
	}
	if !strings.Contains(c.out.(*bytes.Buffer).String(), "Access token") {
		t.Fatal("the label is missing")
	}
}

func TestAskTokenCancels(t *testing.T) {
	for _, tc := range []struct {
		name    string
		secrets []string
	}{
		{"empty", []string{""}},
		{"eof", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := askToken(fakeConsole(nil, tc.secrets)); err != libconfig.ErrCancelled {
				t.Fatalf("err = %v, want the canceled error", err)
			}
		})
	}
}

func TestAskName(t *testing.T) {
	cases := []struct {
		name    string
		lines   []string
		want    string
		wantErr bool
	}{
		{"default", []string{""}, "default", false},
		{"given", []string{"prod-eu"}, "prod-eu", false},
		{"retry", []string{"bad name", "prod"}, "prod", false},
		{"invalid twice", []string{"bad name", "bad name"}, "", true},
		{"eof", nil, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := askName(fakeConsole(tc.lines, nil))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("name = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAskTargetKeepsTheFlaggedName(t *testing.T) {
	c := fakeConsole([]string{"https://wiki.example.com"}, []string{"s3cr3t"})
	target, err := askTarget(c, "beta")
	if err != nil {
		t.Fatalf("askTarget: %v", err)
	}
	if target.Name != "beta" {
		t.Fatalf("name = %q, want the flagged one", target.Name)
	}
	if target.URL != "https://wiki.example.com" || target.Token != "s3cr3t" {
		t.Fatalf("target = %+v", target)
	}
}
