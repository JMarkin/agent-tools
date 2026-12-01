package client

import (
	"context"
	"net/http"
)

// cookieSpanKey carries one request's cookie collector through its hops.
type cookieSpanKey struct{}

// cookieSpan accumulates the Set-Cookie headers of one redirect chain.
type cookieSpan struct{ cookies []*http.Cookie }

// add records the cookies of one hop. A nil span means no collector is attached.
func (s *cookieSpan) add(h http.Header) {
	if s == nil {
		return
	}
	s.cookies = append(s.cookies, hopCookies(h)...)
}

// hopCookies parses the Set-Cookie headers of one hop.
func hopCookies(h http.Header) []*http.Cookie {
	return (&http.Response{Header: h}).Cookies()
}

// withCookieSpan attaches a collector that redirect hooks reach via the hop request.
func withCookieSpan(ctx context.Context) (context.Context, *cookieSpan) {
	span := &cookieSpan{}
	return context.WithValue(ctx, cookieSpanKey{}, span), span
}

// spanFrom returns the collector of ctx, or nil when the request carries none.
func spanFrom(ctx context.Context) *cookieSpan {
	span, _ := ctx.Value(cookieSpanKey{}).(*cookieSpan)
	return span
}
