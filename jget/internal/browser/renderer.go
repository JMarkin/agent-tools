package browser

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/plan"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Renderer drives the engine or a chrome-family browser and returns HTML.
// Render satisfies fetch.Browser.
type Renderer struct {
	Path   string
	CDPURL string
	// Artifact is the engine image; when set and nothing is attached, every
	// render gets its own machine.
	Artifact string
	// HostPort is the planned loopback port; zero lets the launcher pick one.
	HostPort int
	Timeout  time.Duration
	Idle     time.Duration
	// Launcher replaces the machine launcher in tests.
	Launcher func(ctx context.Context) (string, func(), error)
}

// Render loads the target and returns the outer HTML of the page. Cookies reach
// the engine session before the first navigation.
func (r *Renderer) Render(ctx context.Context, target string, cookies []*http.Cookie) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, plan.Timeout(r.Timeout))
	defer cancel()
	bctx, release, err := r.browser(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	if len(cookies) > 0 {
		// A rejected cookie set is not a failed render: the page loads signed out.
		setCookies := chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, network.SetCookies, network.SetCookiesParams{Cookies: cookieParams(cookies)})
			return err
		})
		_, _ = chromedp.Run(bctx, setCookies)
	}

	nav := idleWaiter{last: time.Now()}
	if err := chromedp.Listen(bctx, nav.event); err != nil {
		return nil, errs.Wrap(errs.Network, err, "start browser")
	}
	if err := chromedp.Do(bctx, chromedp.Navigate(target), r.settle(&nav)); err != nil {
		return nil, errs.Wrap(errs.Network, err, "render %s", target)
	}
	// Evaluate, not DOM.getOuterHTML: the engine answers Runtime but not DOM.
	html, err := chromedp.Run(bctx, chromedp.Evaluate[string]("document.documentElement.outerHTML"))
	if err != nil {
		return nil, errs.Wrap(errs.Network, err, "capture html of %s", target)
	}
	if strings.TrimSpace(html) == "" {
		return nil, errs.New(errs.Unreadable, "browser returned an empty page")
	}
	return []byte(html), nil
}

// Available reports whether a render could start: an attached endpoint, a
// configured browser or an engine artifact.
func (r *Renderer) Available() bool {
	return r.CDPURL != "" || r.Path != "" || r.Artifact != "" || r.Launcher != nil
}

// quiet drops chromedp's event-decode noise: the engine emits events this
// client cannot parse, and none of them is the render's failure.
func quiet(string, ...any) {}

// browser returns a browser context and its release: attached when a CDP URL is
// set, launched from the configured executable, or a machine per render.
func (r *Renderer) browser(ctx context.Context) (context.Context, func(), error) {
	if plan.Attach(r.CDPURL) {
		actx, cancel := remote.NewAllocator(ctx, r.CDPURL)
		bctx, cancelBrowser := chromedp.NewContext(actx)
		return bctx, func() { cancelBrowser(); cancel() }, nil
	}
	if r.Path != "" {
		if info, err := os.Stat(r.Path); err != nil || info.IsDir() {
			return nil, nil, errs.New(errs.Unreadable, "no browser executable at %s", r.Path).
				WithHint("install Chrome, Chromium, Brave or Edge, or pass --browser-path or --cdp-url")
		}
		opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(r.Path))
		actx, cancel := chromedp.NewExecAllocator(ctx, opts...)
		bctx, cancelBrowser := chromedp.NewContext(actx)
		return bctx, func() { cancelBrowser(); cancel() }, nil
	}
	start := r.Launcher
	if start == nil {
		if r.Artifact == "" {
			return nil, nil, errs.New(errs.Unreadable, "no render engine configured").
				WithHint("pass --cdp-url or --browser-path, or build the engine artifact")
		}
		start = (&Launcher{Artifact: r.Artifact, HostPort: r.HostPort}).Start
	}
	url, stop, err := start(ctx)
	if err != nil {
		return nil, nil, err
	}
	actx, cancel := remote.NewAllocator(ctx, url)
	bctx, cancelBrowser := chromedp.NewContext(actx, chromedp.WithErrorf(quiet))
	return bctx, func() { cancelBrowser(); cancel(); stop() }, nil
}

// cookieParams maps request cookies onto the CDP form the engine accepts.
func cookieParams(cookies []*http.Cookie) []*network.CookieParam {
	params := make([]*network.CookieParam, 0, len(cookies))
	for _, c := range cookies {
		p := &network.CookieParam{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HTTPOnly: c.HttpOnly}
		if !c.Expires.IsZero() {
			p.Expires = cdp.TimeSinceEpoch(float64(c.Expires.Unix()))
		}
		params = append(params, p)
	}
	return params
}

// settle waits until the network is quiet, and returns on the deadline so the
// caller still gets the HTML captured so far.
func (r *Renderer) settle(nav *idleWaiter) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, _ *chromedp.Target) error {
		idle := plan.Idle(r.Idle)
		tick := time.NewTicker(plan.PollStep(idle))
		defer tick.Stop()
		giveUp := time.Now().Add(plan.GiveUp(idle))
		for {
			if nav.quiet(idle) || time.Now().After(giveUp) {
				return nil
			}
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
	})
}

// idleWaiter counts in-flight requests and remembers the last network event.
type idleWaiter struct {
	mu       sync.Mutex
	inflight int
	last     time.Time
}

// event feeds one browser event to the waiter. chromedp calls it on the tab
// reader goroutine, so it only takes the lock.
func (w *idleWaiter) event(ev any) {
	switch ev.(type) {
	case *network.EventRequestWillBeSent:
		w.advance(1)
	case *network.EventLoadingFinished, *network.EventLoadingFailed:
		w.advance(-1)
	}
}

// advance moves the in-flight count and stamps the event time.
func (w *idleWaiter) advance(delta int) {
	w.mu.Lock()
	w.inflight = max(w.inflight+delta, 0)
	w.last = time.Now()
	w.mu.Unlock()
}

// quiet reports whether nothing moved for the idle window.
func (w *idleWaiter) quiet(idle time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return plan.Quiet(w.inflight, w.last, time.Now(), idle)
}
