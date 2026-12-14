package client

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestURLLoggingTransport(t *testing.T) {
	for _, failure := range []bool{false, true} {
		var logs bytes.Buffer
		c := newTestClient(t, func(o *Options) { o.Log = liblog.New(&logs, "jget", liblog.LevelTrace) })
		c.transport = loggingTransportFunc(func(_ context.Context, req *Request) (*Response, error) {
			if failure {
				return nil, errors.New(req.URL.String())
			}
			return &Response{Status: 200, Header: http.Header{}, Body: []byte("ok"), FinalURL: req.URL}, nil
		})
		target, err := url.Parse("http://unregistered-user:unregistered-password@127.0.0.1/private-path?access_token=unregistered-query#unregistered-fragment")
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Do(context.Background(), &Request{Method: http.MethodGet, URL: target})
		if (err != nil) != failure {
			t.Fatalf("unexpected result: %v", err)
		}
		got := logs.String()
		for _, secret := range []string{"unregistered-user", "unregistered-password", "unregistered-query", "unregistered-fragment", "private-path"} {
			if strings.Contains(got, secret) {
				t.Fatalf("private URL data in logs: %s", got)
			}
		}
		if !strings.Contains(got, "debug: GET http://127.0.0.1 ") {
			t.Fatalf("missing origin: %s", got)
		}
		if !failure && !strings.Contains(got, "trace: response http://127.0.0.1: status=200 bytes=2") {
			t.Fatalf("missing metadata: %s", got)
		}
	}
}
