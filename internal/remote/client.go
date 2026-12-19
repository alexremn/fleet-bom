// SPDX-License-Identifier: Apache-2.0

package remote

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	defaultBaseURL = "https://api.github.com"
	apiVersion     = "2022-11-28"
	requestTimeout = 30 * time.Second

	// maxRequests is the number of requests in flight. GitHub's secondary
	// limits punish more.
	maxRequests = 8
	// maxJSON is far above the 7 MB that GitHub documents for a tree.
	maxJSON = 64 << 20

	maxRedirects = 10
	maxWaits     = 3  // for a secondary rate limit, per request
	maxWait      = 60 // seconds; also GitHub's advice when the answer names no time
)

// backoff holds the waits after a network error or a 5xx.
var backoff = []time.Duration{time.Second, 2 * time.Second}

// errRateLimit stands for every request that is not made any more.
var errRateLimit = errors.New("GitHub API rate limit exhausted")

// redirectError is a redirect that is not followed.
type redirectError string

func (e redirectError) Error() string { return string(e) }

// requestError shows the method and the path of a request, never its query, the
// token or the answer.
type requestError struct {
	path   string
	status int // 0 when there was no answer
	reason string
}

func (e *requestError) Error() string { return "GET " + e.path + ": " + e.reason }

// unexpected is the error for a 200 that does not hold what was asked for.
func unexpected(u *url.URL) error {
	return &requestError{path: u.EscapedPath(), reason: "unexpected answer"}
}

type client struct {
	http      *http.Client
	base      *url.URL
	token     string
	userAgent string
	log       io.Writer
	slots     chan struct{} // one per request in flight

	stopping  sync.Once
	reset     int64 // Unix time at which the rate limit ends, 0 when unknown; set before exhausted
	exhausted atomic.Bool
	announce  sync.Once
}

func newClient(cfg Config) (*client, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("reading repositories from GitHub needs a token in GITHUB_TOKEN")
	}
	if cfg.Org == "" && len(cfg.Repos) == 0 {
		return nil, errors.New("no organisation and no repository given")
	}
	if cfg.Org != "" && !ownerSyntax.MatchString(cfg.Org) {
		return nil, fmt.Errorf("%q is not the name of an organisation", cfg.Org)
	}
	for _, name := range cfg.Repos {
		if !validRepo(name) {
			return nil, fmt.Errorf("%q is not a repository name of the form owner/name", name)
		}
	}
	base, err := parseBase(cmp.Or(cfg.BaseURL, defaultBaseURL))
	if err != nil {
		return nil, err
	}
	c := &client{
		base: base, token: strings.TrimSpace(cfg.Token), userAgent: cmp.Or(cfg.UserAgent, "fleet-bom"),
		log: cfg.Log, slots: make(chan struct{}, maxRequests),
	}
	if c.log == nil {
		c.log = io.Discard
	}
	own := http.Client{Timeout: requestTimeout}
	if cfg.Client != nil {
		own = *cfg.Client
	}
	own.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		switch {
		case !c.onBase(r.URL):
			return redirectError("refused a redirect to another host")
		case len(via) >= maxRedirects:
			return redirectError("too many redirects")
		}
		return nil
	}
	c.http = &own
	return c, nil
}

// parseBase refuses every URL over which the token could leak. The error does
// not repeat the URL: it may hold a password.
func parseBase(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("GITHUB_API_URL must look like https://api.github.com or https://host/api/v3")
	}
	loopback := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback) {
		return nil, errors.New("GITHUB_API_URL must use https: the token would travel in clear")
	}
	return u, nil
}

// onBase reports whether the token may be sent to u.
func (c *client) onBase(u *url.URL) bool {
	return u.Scheme == c.base.Scheme && strings.EqualFold(u.Host, c.base.Host)
}

// url appends an escaped path, with its query, to the base URL.
func (c *client) url(path string) (*url.URL, error) { return url.Parse(c.base.String() + path) }

func (c *client) logf(format string, args ...any) { _, _ = fmt.Fprintf(c.log, format+"\n", args...) }

// answer is a complete HTTP response.
type answer struct {
	status int
	header http.Header
	body   []byte
}

func (c *client) getJSON(ctx context.Context, u *url.URL, into any) (http.Header, error) {
	a, err := c.get(ctx, u, "application/vnd.github+json", maxJSON)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(a.body, into) != nil {
		return nil, unexpected(u)
	}
	return a.header, nil
}

// get returns the answer with status 200, or an error that is safe to show. It
// keeps its slot while it waits, so a limited server soon gets no requests.
func (c *client) get(ctx context.Context, u *url.URL, accept string, limit int64) (answer, error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return answer{}, ctx.Err()
	}
	for failures, waits := 0, 0; ; {
		if ctx.Err() != nil {
			return answer{}, ctx.Err()
		}
		if c.exhausted.Load() {
			return answer{}, c.rateLimited()
		}
		a, err := c.try(ctx, u, accept, limit)
		if ctx.Err() != nil {
			return answer{}, ctx.Err()
		}
		if a.header.Get("X-RateLimit-Remaining") == "0" {
			reset, _ := strconv.ParseInt(a.header.Get("X-RateLimit-Reset"), 10, 64)
			c.stop(reset)
		}
		if err == nil && a.status == http.StatusOK {
			return a, nil
		}

		seconds, limited := a.limited()
		var pause time.Duration
		switch {
		case limited && c.exhausted.Load():
			return answer{}, c.rateLimited()
		case limited && (seconds > maxWait || waits == maxWaits):
			c.stop(time.Now().Unix() + seconds)
			return answer{}, c.rateLimited()
		case limited:
			pause = time.Duration(seconds) * time.Second
			waits++
		case isTransient(a, err) && failures < len(backoff):
			pause = backoff[failures]
			failures++
		default:
			return answer{}, &requestError{path: u.EscapedPath(), status: a.status, reason: reason(a, err)}
		}
		if err := sleep(ctx, pause); err != nil {
			return answer{}, err
		}
	}
}

// try makes one attempt.
func (c *client) try(ctx context.Context, u *url.URL, accept string, limit int64) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return answer{}, err
	}
	if int64(len(body)) > limit {
		return answer{}, errTooLong
	}
	return answer{status: resp.StatusCode, header: resp.Header, body: body}, nil
}

var errTooLong = errors.New("the answer is too large")

// limited reports whether the answer is about a rate limit and how many
// seconds to wait. A 403 is also GitHub's answer for a missing permission; its
// text is then the only difference.
func (a answer) limited() (seconds int64, limited bool) {
	after := a.header.Get("Retry-After")
	switch a.status {
	case http.StatusTooManyRequests:
	case http.StatusForbidden:
		if after == "" && a.header.Get("X-RateLimit-Remaining") != "0" &&
			!bytes.Contains(bytes.ToLower(a.body), []byte("secondary rate limit")) {
			return 0, false
		}
	default:
		return 0, false
	}
	seconds, err := strconv.ParseInt(after, 10, 32)
	if errors.Is(err, strconv.ErrSyntax) || seconds < 0 {
		return maxWait, true
	}
	return seconds, true // out of range: the largest value
}

// stop ends all requests. reset is a Unix time, 0 when not known.
func (c *client) stop(reset int64) {
	c.stopping.Do(func() {
		c.reset = reset
		c.exhausted.Store(true)
	})
}

// rateLimited says once when to try again. Only the log gets the time: the
// report must not depend on it.
func (c *client) rateLimited() error {
	c.announce.Do(func() {
		when := ""
		if c.reset > 0 {
			when = "; it resets at " + time.Unix(c.reset, 0).UTC().Format(time.RFC3339)
		}
		c.logf("%v%s", errRateLimit, when)
	})
	return errRateLimit
}

func isTransient(a answer, err error) bool {
	var redirect redirectError
	if err != nil {
		return !errors.As(err, &redirect) && !errors.Is(err, errTooLong)
	}
	return a.status >= http.StatusInternalServerError
}

// reason describes a failure in words that are the same on every run. The text
// of an unknown error is not shown: net/http puts URLs and local ports in it.
func reason(a answer, err error) string {
	var (
		redirect    redirectError
		timeout     net.Error
		unresolved  *net.DNSError
		certificate *tls.CertificateVerificationError
		system      syscall.Errno
	)
	switch {
	case err == nil && a.status == http.StatusNotFound:
		return "HTTP 404 Not Found (it does not exist or this token cannot see it)"
	case err == nil:
		return strings.TrimSpace(fmt.Sprintf("HTTP %d %s", a.status, http.StatusText(a.status)))
	case errors.As(err, &redirect):
		return redirect.Error()
	case errors.Is(err, errTooLong):
		return errTooLong.Error()
	case errors.As(err, &timeout) && timeout.Timeout():
		return "timed out"
	case errors.As(err, &unresolved):
		return "host not found"
	case errors.As(err, &certificate):
		return "the certificate of the server cannot be verified"
	case errors.As(err, &system):
		return system.Error()
	}
	return "network error"
}

// nextLink finds the target of rel="next" in a Link header.
var nextLink = regexp.MustCompile(`<([^>]*)>\s*;[^<]*\brel="?next\b`)

// nextPage returns nil after the last page.
func (c *client) nextPage(current *url.URL, header http.Header) (*url.URL, error) {
	match := nextLink.FindStringSubmatch(strings.Join(header.Values("Link"), ", "))
	if match == nil {
		return nil, nil
	}
	next, err := current.Parse(match[1])
	if err != nil {
		return nil, unexpected(current)
	}
	if !c.onBase(next) {
		return nil, &requestError{path: current.EscapedPath(), reason: "the next page is on another host"}
	}
	return next, nil
}

// sleep waits for d or for the end of ctx. Tests replace it.
var sleep = func(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
