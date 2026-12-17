package main

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestReachError(t *testing.T) {
	wrap := func(e error) error { return &url.Error{Op: "Post", URL: "https://api.github.com/graphql", Err: e} }
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"dns", wrap(&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "api.github.com"}}), "Could not find GitHub"},
		{"refused", wrap(&net.OpError{Op: "dial", Err: errors.New("connectex: refused")}), "Could not connect to GitHub"},
		{"deadline", wrap(context.DeadlineExceeded), "took too long"},
		{"cert", wrap(x509.UnknownAuthorityError{}), "secure connection"},
		{"canceled", wrap(context.Canceled), "interrupted"},
		{"other", wrap(errors.New("EOF")), "Could not reach GitHub. Check your internet connection."},
	}
	for _, c := range cases {
		got := reachError(c.err).Error()
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q does not contain %q", c.name, got, c.want)
		}
		if strings.Contains(got, "api.github.com/graphql") || strings.Contains(got, "Post ") {
			t.Errorf("%s: leaks the raw request text: %q", c.name, got)
		}
	}
	if got := reachError(wrap(errors.New("EOF"))).Error(); !strings.HasSuffix(got, "(EOF)") {
		t.Errorf("other errors keep their reason: %q", got)
	}
}

// Real failures from the real http client, so the classification is not only tested on made-up errors.
func TestReachErrorFromRealRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	addr := srv.URL
	srv.Close() // nothing listens here any more
	_, err := http.Get(addr)
	if got := reachError(err).Error(); !strings.Contains(got, "Could not connect to GitHub") {
		t.Errorf("closed port: %q", got)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer slow.Close()
	_, err = (&http.Client{Timeout: 50 * time.Millisecond}).Get(slow.URL)
	if got := reachError(err).Error(); !strings.Contains(got, "took too long") {
		t.Errorf("timeout: %q", got)
	}

	_, err = http.Get("http://notibai-missing.invalid/")
	if got := reachError(err).Error(); !strings.Contains(got, "Could not find GitHub") && !strings.Contains(got, "Could not connect") {
		t.Errorf("unknown host: %q", got)
	}
}
