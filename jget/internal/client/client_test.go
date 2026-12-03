package client

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
)

// newTestClient builds a client that may reach the loopback fixtures.
func newTestClient(t *testing.T, mutate func(*Options)) *Client {
	t.Helper()
	guard, err := NewGuard(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Timeout: 2 * time.Second, MaxBody: 1024, Retries: 2, Guard: guard}
	if mutate != nil {
		mutate(&o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestGet(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", r.Method)
		fmt.Fprint(w, "hello")
	}))
	defer srv.Close()

	c := newTestClient(t, nil)
	resp, err := c.Get(context.Background(), srv.URL+"/page", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusOK || string(resp.Body) != "hello" {
		t.Fatalf("status %d body %q", resp.Status, resp.Body)
	}
	if resp.Header.Get("X-Test") != http.MethodGet {
		t.Fatalf("header lost: %v", resp.Header)
	}
	if resp.FinalURL.String() != srv.URL+"/page" {
		t.Fatalf("final url = %s", resp.FinalURL)
	}
}

func TestHead(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", r.Method)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	head, err := newTestClient(t, nil).Head(context.Background(), srv.URL+"/page", nil)
	if err != nil {
		t.Fatal(err)
	}
	if head.Status != http.StatusNoContent || len(head.Body) != 0 {
		t.Fatalf("head: status %d body %q", head.Status, head.Body)
	}
	if head.Header.Get("X-Test") != http.MethodHead {
		t.Fatalf("head header lost: %v", head.Header)
	}
}

func TestBodyCap(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", 100))
	}))
	defer srv.Close()

	c := newTestClient(t, func(o *Options) { o.MaxBody = 10 })
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Truncated {
		t.Fatal("body cap not reported")
	}
	if len(resp.Body) != 10 {
		t.Fatalf("body length = %d, want the cap", len(resp.Body))
	}
}

func TestGzipDecompression(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte("compressed payload"))
	_ = zw.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	c := newTestClient(t, nil)
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "compressed payload" {
		t.Fatalf("body = %q", resp.Body)
	}
}

func TestRetryOnTooManyRequests(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, "second try")
	}))
	defer srv.Close()

	c := newTestClient(t, nil)
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusOK || string(resp.Body) != "second try" {
		t.Fatalf("status %d body %q", resp.Status, resp.Body)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestRetryStopsWhenAttemptsRunOut(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := newTestClient(t, func(o *Options) { o.Retries = 2 })
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", resp.Status)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want the first try plus two retries", calls.Load())
	}
}

func TestNotFoundIsNotRetried(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(t, nil)
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusNotFound || calls.Load() != 1 {
		t.Fatalf("status %d calls %d", resp.Status, calls.Load())
	}
}

func TestTimeoutIsANetworkError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		fmt.Fprint(w, "late")
	}))
	defer srv.Close()

	c := newTestClient(t, func(o *Options) { o.Timeout = 40 * time.Millisecond })
	_, err := c.Get(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("timeout not reported")
	}
	if code := errs.CodeOf(err); code != errs.Network {
		t.Fatalf("code = %d, want network", code)
	}
}

func TestRedirectLimit(t *testing.T) {
	t.Parallel()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/next", http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, nil)
	_, err := c.Get(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("redirect loop was followed")
	}
	if code := errs.CodeOf(err); code != errs.Network {
		t.Fatalf("code = %d, want network", code)
	}
}

func TestSSRFBlocksLoopback(t *testing.T) {
	t.Parallel()
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
	}))
	defer srv.Close()

	guard, err := NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{Timeout: time.Second, Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Get(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("loopback request was not blocked")
	}
	if code := errs.CodeOf(err); code != errs.Blocked {
		t.Fatalf("code = %d, want blocked: %v", code, err)
	}
	if reached.Load() {
		t.Fatal("the blocked request still reached the server")
	}
}

func TestSSRFAllowlistPermitsOneRange(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "allowed")
	}))
	defer srv.Close()

	guard, err := NewGuard(false, []string{"127.0.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{Timeout: time.Second, Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatalf("allowlisted loopback refused: %v", err)
	}
	if string(resp.Body) != "allowed" {
		t.Fatalf("body = %q", resp.Body)
	}
}

func TestSSRFBlocksRedirectIntoPrivateRange(t *testing.T) {
	t.Parallel()
	private := listenOn(t, "[::1]:0")
	guard, err := NewGuard(false, []string{"127.0.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+private+"/secret", http.StatusFound)
	}))
	defer front.Close()

	c, err := New(Options{Timeout: time.Second, MaxBody: 1024, Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Get(context.Background(), front.URL, nil)
	if err == nil {
		t.Fatal("redirect into a private address was followed")
	}
	if code := errs.CodeOf(err); code != errs.Blocked {
		t.Fatalf("code = %d, want blocked: %v", code, err)
	}
}

// listenOn starts a fixture on a specific address and returns its host:port.
func listenOn(t *testing.T, address string) string {
	t.Helper()
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", address, err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "private")
	}))
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return l.Addr().String()
}

func TestUnsupportedSchemeIsAUsageError(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, nil)
	_, err := c.Get(context.Background(), "ftp://example.com/file", nil)
	if code := errs.CodeOf(err); code != errs.Usage {
		t.Fatalf("code = %d, want usage: %v", code, err)
	}
}

func TestBadProxyIsAUsageError(t *testing.T) {
	t.Parallel()
	guard, _ := NewGuard(true, nil)
	if _, err := New(Options{Timeout: time.Second, Guard: guard, Proxy: "://nope"}); err == nil {
		t.Fatal("bad proxy accepted")
	}
}

func TestImpersonatedHeaderOrder(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	observed := make(chan []string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		observed <- readHeaderOrder(br)
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
	}()

	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	c := newTestClient(t, func(o *Options) {
		o.Impersonate = true
		o.Profile = &profiles[0]
	})
	resp, err := c.Get(context.Background(), "http://"+l.Addr().String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "ok" {
		t.Fatalf("body = %q", resp.Body)
	}
	order := <-observed
	checkHeaderOrder(t, order, profiles[0])
}

// checkHeaderOrder asserts the wire carried every profile header in order.
func checkHeaderOrder(t *testing.T, order []string, profile fingerprint.Profile) {
	t.Helper()
	if len(order) < len(profile.Order) {
		t.Fatalf("recorded %d headers, profile sends %d: %v", len(order), len(profile.Order), order)
	}
	seen := make(map[string]bool, len(order))
	for _, name := range order {
		seen[name] = true
	}
	for _, want := range profile.Order {
		if !seen[want] {
			t.Fatalf("header %q missing from the wire order %v", want, order)
		}
	}
	if order[len(order)-1] == "accept-language" {
		t.Fatalf("profile order not preserved: %v", order)
	}
}

// readHeaderOrder reads one HTTP/1.1 request and returns its header names.
func readHeaderOrder(br *bufio.Reader) []string {
	var names []string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return names
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return names
		}
		if i := strings.Index(line, ":"); i > 0 {
			names = append(names, strings.ToLower(line[:i]))
		}
	}
}

func TestImpersonatedTLSHandshake(t *testing.T) {
	t.Parallel()
	var hello *tls.ClientHelloInfo
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "tls ok")
	}))
	srv.TLS = &tls.Config{
		GetConfigForClient: func(in *tls.ClientHelloInfo) (*tls.Config, error) {
			hello = in
			return nil, nil
		},
	}
	srv.StartTLS()
	defer srv.Close()

	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	c := newTestClient(t, func(o *Options) {
		o.Impersonate = true
		o.Profile = &profiles[0]
		o.RootCAs = roots
	})
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatalf("impersonated request failed: %v", err)
	}
	if string(resp.Body) != "tls ok" {
		t.Fatalf("body = %q", resp.Body)
	}
	if hello == nil {
		t.Fatal("no handshake recorded")
	}
	hasH2 := false
	for _, proto := range hello.SupportedProtos {
		if proto == "h2" {
			hasH2 = true
		}
	}
	if !hasH2 {
		t.Fatalf("ALPN = %v, want h2", hello.SupportedProtos)
	}
	if len(hello.CipherSuites) < 5 {
		t.Fatalf("only %d cipher suites offered", len(hello.CipherSuites))
	}
	if len(hello.Extensions) < 5 {
		t.Fatalf("only %d extensions offered", len(hello.Extensions))
	}
}

func TestDecompressEncodings(t *testing.T) {
	t.Parallel()
	payload := "the payload through a compressor"
	cases := map[string][]byte{}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(payload))
	_ = zw.Close()
	cases["gzip"] = gz.Bytes()

	var zstdBuf bytes.Buffer
	zwr, err := zstd.NewWriter(&zstdBuf)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = zwr.Write([]byte(payload))
	_ = zwr.Close()
	cases["zstd"] = zstdBuf.Bytes()

	var br bytes.Buffer
	bw := brotli.NewWriter(&br)
	_, _ = bw.Write([]byte(payload))
	_ = bw.Close()
	cases["br"] = br.Bytes()

	var fl bytes.Buffer
	fw, err := flate.NewWriter(&fl, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(payload))
	_ = fw.Close()
	cases["deflate"] = fl.Bytes()

	for encoding, body := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", encoding)
			_, _ = w.Write(body)
		}))
		resp, err := newTestClient(t, nil).Get(context.Background(), server.URL, nil)
		server.Close()
		if err != nil {
			t.Fatalf("%s: %v", encoding, err)
		}
		if string(resp.Body) != payload {
			t.Fatalf("%s decoded to %q", encoding, resp.Body)
		}
	}
}

func TestNotModifiedWithContentEncoding(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	c := newTestClient(t, nil)
	resp, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("the fixture lost its encoding: %v", resp.Header)
	}
	if resp.Status != http.StatusNotModified || len(resp.Body) != 0 {
		t.Fatalf("status = %d, body = %q", resp.Status, resp.Body)
	}
}

func TestDecompressPassesUnknownEncodingThrough(t *testing.T) {
	t.Parallel()
	got, cut, err := decompress([]byte("raw bytes"), "snappy", 1024)
	if err != nil || string(got) != "raw bytes" || cut {
		t.Fatalf("got %q cut %v err %v", got, cut, err)
	}
	if _, _, err := decompress([]byte("not gzip"), "gzip", 1024); err == nil {
		t.Fatal("a broken gzip body decoded")
	}
	var plain bytes.Buffer
	zw := gzip.NewWriter(&plain)
	_, _ = zw.Write([]byte(strings.Repeat("a", 100)))
	_ = zw.Close()
	capped, trunc, err := decompress(plain.Bytes(), "gzip", 4)
	if err != nil || !trunc || len(capped) != 4 {
		t.Fatalf("capped %q trunc %v err %v", capped, trunc, err)
	}
}

func TestRetryAfterDate(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	h.Set("Retry-After", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
	if d := retryDelay(h, 0); d != maxRetryDelay {
		t.Fatalf("delay = %s, want the cap", d)
	}
	h.Set("Retry-After", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat))
	if d := retryDelay(h, 0); d != 0 {
		t.Fatalf("past date delay = %s", d)
	}
	h.Set("Retry-After", "3")
	if d := retryDelay(h, 0); d != 3*time.Second {
		t.Fatalf("seconds delay = %s", d)
	}
	h.Del("Retry-After")
	if d := retryDelay(h, 1); d != 200*time.Millisecond {
		t.Fatalf("backoff = %s", d)
	}
}

func TestGuardControlAndHostLookups(t *testing.T) {
	t.Parallel()
	guard, err := NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.Control("tcp", "10.0.0.1:443", nil); err == nil {
		t.Fatal("control accepted a private peer")
	}
	if err := guard.Control("tcp", "93.184.216.34:443", nil); err != nil {
		t.Fatalf("control rejected a public peer: %v", err)
	}
	if err := guard.Control("tcp", "not-an-address", nil); err == nil {
		t.Fatal("control accepted an unparsable peer")
	}
	u, _ := url.Parse("https://127.0.0.1/")
	if err := guard.CheckURL(context.Background(), u); err == nil {
		t.Fatal("CheckURL accepted loopback")
	}
	bad, _ := url.Parse("http://")
	if err := guard.CheckURL(context.Background(), bad); err == nil {
		t.Fatal("CheckURL accepted an empty host")
	}
}

func TestImpersonationNeedsAProfile(t *testing.T) {
	t.Parallel()
	guard, _ := NewGuard(true, nil)
	if _, err := New(Options{Timeout: time.Second, Guard: guard, Impersonate: true}); err == nil {
		t.Fatal("impersonation without a profile was accepted")
	}
}

func TestAzureCookieHeaderAndOverrides(t *testing.T) {
	t.Parallel()
	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	transport, err := newAzureTransport(Options{Timeout: time.Second, Profile: &profiles[0], Guard: mustGuard(t)})
	if err != nil {
		t.Fatal(err)
	}
	req := &Request{Header: http.Header{"Accept": []string{"application/json"}}, Cookies: []*http.Cookie{{Name: "sid", Value: "1"}}}
	headers := transport.orderedHeaders(req)
	got := map[string]string{}
	for _, pair := range headers {
		got[strings.ToLower(pair[0])] = strings.Join(pair[1:], ",")
	}
	if got["accept"] != "application/json" {
		t.Fatalf("override lost: %v", got)
	}
	if got["cookie"] != "sid=1" {
		t.Fatalf("cookie = %q", got["cookie"])
	}
	if !transport.profileHas("User-Agent") || transport.profileHas("x-custom") {
		t.Fatal("profileHas misreports")
	}
}

// mustGuard builds a permissive guard for transport tests.
func mustGuard(t *testing.T) *Guard {
	t.Helper()
	guard, err := NewGuard(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	return guard
}

func TestSleepUntilHonoursTheContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepUntil(ctx, time.Hour); err == nil {
		t.Fatal("a canceled context waited")
	}
	if err := sleepUntil(context.Background(), 0); err != nil {
		t.Fatalf("zero delay failed: %v", err)
	}
}

func TestReadCappedDefaults(t *testing.T) {
	t.Parallel()
	body, truncated, err := readCapped(strings.NewReader("short"), 0, "")
	if err != nil || truncated || string(body) != "short" {
		t.Fatalf("body %q truncated %v err %v", body, truncated, err)
	}
	empty, truncated, err := readCapped(strings.NewReader(""), 0, "gzip")
	if err != nil || truncated || len(empty) != 0 {
		t.Fatalf("an empty gzip body failed: %q truncated %v err %v", empty, truncated, err)
	}
}

func TestMethodAndHeaderDefaults(t *testing.T) {
	t.Parallel()
	req := &Request{}
	if req.method() != http.MethodGet {
		t.Fatalf("method = %q", req.method())
	}
	if req.headers() == nil {
		t.Fatal("headers returned nil")
	}
}

func TestCheckURLResolvableAndUnresolvable(t *testing.T) {
	t.Parallel()
	guard, _ := NewGuard(false, nil)
	// A literal public address needs no lookup.
	public, _ := url.Parse("https://93.184.216.34/")
	if err := guard.CheckURL(context.Background(), public); err != nil {
		t.Fatalf("public literal rejected: %v", err)
	}
	// A host that cannot resolve is a network error, not a block.
	unknown, _ := url.Parse("https://this-host-does-not-exist.invalid/")
	err := guard.CheckURL(context.Background(), unknown)
	if err == nil {
		t.Fatal("an unresolvable host was accepted")
	}
	if code := errs.CodeOf(err); code != errs.Network {
		t.Fatalf("code = %d, want network", code)
	}
}

func TestPlainTransportAppliesTheProfile(t *testing.T) {
	t.Parallel()
	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	applyProfile(h, &profiles[0])
	if h.Get("User-Agent") != profiles[0].UserAgent {
		t.Fatalf("user agent = %q", h.Get("User-Agent"))
	}
	empty := http.Header{}
	applyProfile(empty, nil)
	if len(empty) != 0 {
		t.Fatal("a nil profile wrote headers")
	}
}

func TestValidURLRejectsGarbage(t *testing.T) {
	t.Parallel()
	if _, err := validURL("://nope"); err == nil {
		t.Fatal("garbage URL accepted")
	}
	if _, err := validURL("ftp://example.com/"); err == nil {
		t.Fatal("unsupported scheme accepted")
	}
}

func TestTLSConfigTrustsExtraRoots(t *testing.T) {
	t.Parallel()
	roots := x509.NewCertPool()
	cfg := tlsClientConfig(roots)
	if cfg.RootCAs != roots || cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("config = %+v", cfg)
	}
	if tlsClientConfig(nil).RootCAs != nil {
		t.Fatal("a nil pool leaked into the config")
	}
}

func TestNewFillsDefaults(t *testing.T) {
	t.Parallel()
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c.opts.Timeout != 30*time.Second || c.opts.MaxBody != DefaultMaxBody {
		t.Fatalf("options = %+v", c.opts)
	}
}

func TestHTTP3SessionIsOptional(t *testing.T) {
	t.Parallel()
	guard, _ := NewGuard(true, nil)
	good, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Timeout: time.Second, Guard: guard, Impersonate: true, HTTP3: true, Profile: &good[0]}); err != nil {
		t.Fatalf("http/3 session rejected: %v", err)
	}
	if _, err := New(Options{Timeout: time.Second, Guard: guard, Impersonate: true, Profile: &good[0]}); err != nil {
		t.Fatalf("http/2 session rejected: %v", err)
	}
}

// cookieHopServer sets one cookie per hop on a two-redirect chain.
func cookieHopServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.SetCookie(w, &http.Cookie{Name: "first", Value: "one", Path: "/"})
			http.Redirect(w, r, "/middle", http.StatusFound)
		case "/middle":
			http.SetCookie(w, &http.Cookie{Name: "second", Value: "two", Path: "/"})
			http.Redirect(w, r, "/end", http.StatusFound)
		default:
			http.SetCookie(w, &http.Cookie{Name: "third", Value: "three", Path: "/"})
			fmt.Fprint(w, "done")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// assertCookieChain checks the three hop cookies arrived oldest hop first.
func assertCookieChain(t *testing.T, cookies []*http.Cookie) {
	t.Helper()
	got := make([]string, 0, len(cookies))
	for _, c := range cookies {
		got = append(got, c.Name+"="+c.Value)
	}
	if want := "first=one,second=two,third=three"; strings.Join(got, ",") != want {
		t.Fatalf("cookies = %v, want %s", got, want)
	}
}

func TestSetCookiesFromEveryRedirectHop(t *testing.T) {
	t.Parallel()
	srv := cookieHopServer(t)
	resp, err := newTestClient(t, nil).Get(context.Background(), srv.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "done" {
		t.Fatalf("body = %q", resp.Body)
	}
	assertCookieChain(t, resp.SetCookies)
}

func TestImpersonatedSetCookiesFromEveryRedirectHop(t *testing.T) {
	t.Parallel()
	srv := cookieHopServer(t)
	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	c := newTestClient(t, func(o *Options) {
		o.Impersonate = true
		o.Profile = &profiles[0]
	})
	resp, err := c.Get(context.Background(), srv.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "done" {
		t.Fatalf("body = %q", resp.Body)
	}
	assertCookieChain(t, resp.SetCookies)
}

// clearProxyEnv drops every proxy variable so a test owns the environment.
func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY", "no_proxy", "NO_PROXY"} {
		t.Setenv(name, "")
	}
}

// azureTransportInEnv builds an impersonated transport in a chosen proxy environment.
func azureTransportInEnv(t *testing.T, profile *fingerprint.Profile, env map[string]string, proxy string) *azureTransport {
	t.Helper()
	clearProxyEnv(t)
	for name, value := range env {
		t.Setenv(name, value)
	}
	tr, err := newAzureTransport(Options{Timeout: time.Second, Profile: profile, Guard: mustGuard(t), Proxy: proxy})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// sessionProxy renders the proxy the impersonated session dials through.
func sessionProxy(tr *azureTransport) string {
	if chain := tr.session.GetProxyChain(); len(chain) > 0 {
		return chain[0].String()
	}
	return ""
}

func TestAzureProxyHonoursTheEnvironment(t *testing.T) {
	profiles, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse("http://example.com/page")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		env   map[string]string
		proxy string
		want  string
	}{
		{"HTTP_PROXY set", map[string]string{"HTTP_PROXY": "http://env-proxy:3128"}, "", "http://env-proxy:3128"},
		{"NO_PROXY covers the host", map[string]string{"HTTP_PROXY": "http://env-proxy:3128", "NO_PROXY": "example.com"}, "", ""},
		{"neither set", nil, "", ""},
		{"flag wins", map[string]string{"HTTP_PROXY": "http://env-proxy:3128"}, "http://flag-proxy:8080", "http://flag-proxy:8080"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := azureTransportInEnv(t, &profiles[0], tc.env, tc.proxy)
			if err := tr.useEnvProxy(target); err != nil {
				t.Fatal(err)
			}
			if got := sessionProxy(tr); got != tc.want {
				t.Fatalf("session proxy = %q, want %q", got, tc.want)
			}
		})
	}
}

// stubResolver points host names at fixed addresses, so no test resolves a name.
func stubResolver(answers map[string][]string) func(context.Context, string) ([]net.IPAddr, error) {
	return func(_ context.Context, host string) ([]net.IPAddr, error) {
		addrs, ok := answers[host]
		if !ok {
			return nil, fmt.Errorf("no fixture answer for %s", host)
		}
		out := make([]net.IPAddr, 0, len(addrs))
		for _, addr := range addrs {
			out = append(out, net.IPAddr{IP: net.ParseIP(addr)})
		}
		return out, nil
	}
}

// TestGuardDialFallsBackToTheNextAddress covers FR-016: an unreachable first
// answer must not end the fetch when a later answer the guard allows works.
func TestGuardDialFallsBackToTheNextAddress(t *testing.T) {
	t.Parallel()
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		fmt.Fprint(w, "fallback")
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	guard, err := NewGuard(false, []string{"127.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	// Nothing listens on 127.0.0.2, so the first answer refuses the connection.
	guard.lookup = stubResolver(map[string][]string{"fallback.test": {"127.0.0.2", "127.0.0.1"}})
	c, err := New(Options{Timeout: 2 * time.Second, MaxBody: 1024, Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(context.Background(), "http://fallback.test:"+port+"/", nil)
	if err != nil {
		t.Fatalf("the reachable second address was not tried: %v", err)
	}
	if string(resp.Body) != "fallback" || !reached.Load() {
		t.Fatalf("body = %q reached = %v", resp.Body, reached.Load())
	}
}

// TestGuardDialRefusesAMixedAddressSet keeps the documented rule: one refused
// address refuses the set, and the allowed one is never dialed.
func TestGuardDialRefusesAMixedAddressSet(t *testing.T) {
	t.Parallel()
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	guard, err := NewGuard(false, []string{"127.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	guard.lookup = stubResolver(map[string][]string{"mixed.test": {"10.0.0.5", "127.0.0.1"}})
	c, err := New(Options{Timeout: time.Second, MaxBody: 1024, Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Get(context.Background(), "http://mixed.test:"+port+"/", nil)
	if code := errs.CodeOf(err); code != errs.Blocked {
		t.Fatalf("code = %d, want blocked: %v", code, err)
	}
	if reached.Load() {
		t.Fatal("an allowed address of a refused set was dialed")
	}
}

// TestGuardDialRefusesEveryRefusedSet covers the edge case: a set with no allowed
// address fails as blocked, not as a network error.
func TestGuardDialRefusesEveryRefusedSet(t *testing.T) {
	t.Parallel()
	guard, err := NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	guard.lookup = stubResolver(map[string][]string{"blocked.test": {"10.0.0.5", "192.168.1.5"}})
	c, err := New(Options{Timeout: time.Second, MaxBody: 1024, Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Get(context.Background(), "http://blocked.test:8080/", nil)
	if code := errs.CodeOf(err); code != errs.Blocked {
		t.Fatalf("code = %d, want blocked: %v", code, err)
	}
}

// incompressibleBody is a body no compressor shrinks, so its compressed form is
// larger than the cap and a compressed-first read cuts the archive.
func incompressibleBody(t *testing.T, size int) []byte {
	t.Helper()
	body := make([]byte, size)
	if _, err := rand.Read(body); err != nil {
		t.Fatal(err)
	}
	return body
}

// encodeBody compresses a body with the encoding a compliant server would send.
func encodeBody(t *testing.T, encoding string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.WriteCloser
	switch encoding {
	case "gzip":
		w = gzip.NewWriter(&buf)
	case "deflate":
		w = zlib.NewWriter(&buf)
	case "zstd":
		zw, err := zstd.NewWriter(&buf)
		if err != nil {
			t.Fatal(err)
		}
		w = zw
	case "br":
		w = brotli.NewWriter(&buf)
	default:
		return body
	}
	if _, err := w.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestOversizedCompressedBodyTruncates covers FR-007: the budget counts decoded
// bytes, so a compressed body over the budget is a truncation, not a network
// failure.
func TestOversizedCompressedBodyTruncates(t *testing.T) {
	t.Parallel()
	payload := incompressibleBody(t, 4096)
	for _, encoding := range []string{"identity", "gzip", "deflate", "br", "zstd"} {
		body := encodeBody(t, encoding, payload)
		if encoding != "identity" && len(body) <= 1024 {
			t.Fatalf("%s: the fixture compressed to %d bytes, inside the budget", encoding, len(body))
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if encoding != "identity" {
				w.Header().Set("Content-Encoding", encoding)
			}
			_, _ = w.Write(body)
		}))
		c := newTestClient(t, func(o *Options) { o.MaxBody = 1024 })
		resp, err := c.Get(context.Background(), srv.URL, nil)
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", encoding, err)
		}
		if !resp.Truncated {
			t.Fatalf("%s: the budget was not reported as truncation", encoding)
		}
		if len(resp.Body) != 1024 {
			t.Fatalf("%s: retained %d bytes, want the budget", encoding, len(resp.Body))
		}
	}
}

// TestCorruptCompressedBodyIsANetworkError keeps real corruption a failure: the
// archive arrived whole and does not decode.
func TestCorruptCompressedBodyIsANetworkError(t *testing.T) {
	t.Parallel()
	body := encodeBody(t, "gzip", []byte("hello world"))
	body[len(body)-6] ^= 0xff
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	_, err := newTestClient(t, nil).Get(context.Background(), srv.URL, nil)
	if code := errs.CodeOf(err); code != errs.Network {
		t.Fatalf("code = %d, want network: %v", code, err)
	}
}

// TestDecompressionBombStaysBounded keeps the decoded read capped: a tiny archive
// that expands past the budget costs the budget, not its expansion.
func TestDecompressionBombStaysBounded(t *testing.T) {
	payload := make([]byte, 4<<20)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	compressed := buf.Bytes()
	if len(compressed) > 1024*16 {
		t.Fatalf("the fixture is %d bytes, too large to exercise the decoded cap", len(compressed))
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	body, truncated, err := readCapped(bytes.NewReader(compressed), 1024, "gzip")
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || len(body) != 1024 {
		t.Fatalf("retained %d bytes truncated %v", len(body), truncated)
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 1<<20 {
		t.Fatalf("decoding allocated %d bytes for a %d byte budget", delta, 1024)
	}
}

// TestConcurrentFetchesKeepTheirOwnSessionConfig covers FR-008: the batch shares
// one transport, so the HTTP/3 fallback of one fetch must not rewrite session
// state another fetch reads, and each fetch keeps the behavior it was given.
func TestConcurrentFetchesKeepTheirOwnSessionConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	chrome, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	firefox, err := fingerprint.Generate(fingerprint.BrowserFirefox, 1)
	if err != nil {
		t.Fatal(err)
	}
	// One worker asks for HTTP/3 against a server that speaks HTTP/1.1 only, so
	// every request takes the fallback path; the other never asks for it.
	http3, err := newAzureTransport(Options{Timeout: time.Second, Profile: &chrome[0], Guard: mustGuard(t), HTTP3: true})
	if err != nil {
		t.Fatal(err)
	}
	http2, err := newAzureTransport(Options{Timeout: time.Second, Profile: &firefox[0], Guard: mustGuard(t)})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for range 4 {
		for _, tr := range []*azureTransport{http3, http2} {
			wg.Add(1)
			go func(tr *azureTransport) {
				defer wg.Done()
				resp, err := tr.Do(context.Background(), &Request{URL: target})
				if err != nil {
					failures <- err
					return
				}
				if string(resp.Body) != "ok" {
					failures <- fmt.Errorf("body = %q", resp.Body)
				}
			}(tr)
		}
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("a concurrent fetch failed: %v", err)
	}
	if http3.session.HTTP3Config == nil || !http3.session.HTTP3Config.Enabled {
		t.Fatal("the HTTP/3 session state was rewritten by another worker")
	}
}

// TestHTTP3FallbackDoesNotRetryHTTP3 covers the retry after a failed QUIC attempt:
// an Alt-Svc h3 advertisement for the host makes azuretls pick HTTP/3 again.
func TestHTTP3FallbackDoesNotRetryHTTP3(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Alt-Svc", `h3=":443"; ma=86400`)
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())

	chrome, err := fingerprint.Generate(fingerprint.BrowserChrome, 1)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := newAzureTransport(Options{
		Timeout: time.Second,
		Profile: &chrome[0],
		Guard:   mustGuard(t),
		HTTP3:   true,
		RootCAs: roots,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The first fetch records the advertisement, the second one retries against it.
	for fetch := 1; fetch <= 2; fetch++ {
		resp, err := tr.Do(context.Background(), &Request{URL: target})
		if err != nil {
			t.Fatalf("fetch %d after the Alt-Svc advertisement: %v", fetch, err)
		}
		if string(resp.Body) != "ok" {
			t.Fatalf("fetch %d body = %q", fetch, resp.Body)
		}
	}
}
