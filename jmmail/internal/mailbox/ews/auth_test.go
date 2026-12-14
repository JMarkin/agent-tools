package ews

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

// basicAuthServer accepts exactly one login, so the candidate order is provable.
func basicAuthServer(t *testing.T, accepted string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		encoded := strings.TrimPrefix(header, "Basic ")
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || !strings.HasPrefix(string(raw), accepted+":") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(folderFixture))
	}))
}

func ewsAccount(url string) *config.Account {
	return &config.Account{
		Name:     "work",
		Protocol: "ews",
		Email:    "user@example.com",
		EWS:      &config.EWS{URL: url, Auth: []string{"basic"}},
	}
}

func TestOpenTriesLoginCandidatesInOrder(t *testing.T) {
	server := basicAuthServer(t, "user")
	t.Cleanup(server.Close)

	backend, err := Open(ewsAccount(server.URL), "pa55word", liblog.Logger{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	login, authType := backend.(*Backend).Auth()
	if login != "user" || authType != "basic" {
		t.Fatalf("winner = %q/%q, want the local part", login, authType)
	}
}

func TestOpenReportsRejectedCredentials(t *testing.T) {
	server := basicAuthServer(t, "nobody")
	t.Cleanup(server.Close)

	_, err := Open(ewsAccount(server.URL), "pa55word", liblog.Logger{})
	if errs.Code(err) != errs.CodeAuth {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
	if strings.Contains(err.Error(), "pa55word") {
		t.Fatalf("the password leaked into the error: %v", err)
	}
}

func TestOpenRequiresConfiguredURL(t *testing.T) {
	account := ewsAccount("")
	if _, err := Open(account, "pa55word", liblog.Logger{}); errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
}

func TestOpenReportsAnUnreachableServer(t *testing.T) {
	server := basicAuthServer(t, "user")
	url := server.URL
	server.Close()

	_, err := Open(ewsAccount(url), "pa55word", liblog.Logger{})
	if errs.Code(err) != errs.CodeUnreachable {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
}
