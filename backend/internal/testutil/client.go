package testutil

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// Client issues requests against Env.Handler as one principal. Paths are
// relative to /api/v1 (e.g. "/teams"). A session cookie set by a response
// (login/register/logout) is remembered, like a browser cookie jar.
type Client struct {
	env     *Env
	cookie  string
	bearer  string
	noCSRF  bool
	headers http.Header
}

// Anonymous returns an unauthenticated web client (sends X-Centrum-Client: web).
func (e *Env) Anonymous() *Client { return &Client{env: e, headers: http.Header{}} }

// AsUser returns a web client logged in as u (a fresh session).
func (e *Env) AsUser(u User) *Client {
	e.T.Helper()
	return &Client{env: e, cookie: e.CreateSession(u), headers: http.Header{}}
}

// AsAgent returns a client authenticating with an agent bearer token.
func (e *Env) AsAgent(token string) *Client {
	return &Client{env: e, bearer: token, headers: http.Header{}}
}

// WithoutCSRFHeader returns a copy that omits X-Centrum-Client.
func (c *Client) WithoutCSRFHeader() *Client {
	cp := *c
	cp.headers = c.headers.Clone()
	cp.noCSRF = true
	return &cp
}

// WithHeader returns a copy that sends an extra header.
func (c *Client) WithHeader(key, value string) *Client {
	cp := *c
	cp.headers = c.headers.Clone()
	cp.headers.Set(key, value)
	return &cp
}

// SessionCookie is the current session cookie value ("" when none).
func (c *Client) SessionCookie() string { return c.cookie }

func (c *Client) Get(path string) *Response             { return c.Do(http.MethodGet, path, nil) }
func (c *Client) Post(path string, body any) *Response  { return c.Do(http.MethodPost, path, body) }
func (c *Client) Put(path string, body any) *Response   { return c.Do(http.MethodPut, path, body) }
func (c *Client) Patch(path string, body any) *Response { return c.Do(http.MethodPatch, path, body) }
func (c *Client) Delete(path string) *Response          { return c.Do(http.MethodDelete, path, nil) }

// Do sends a request. body may be nil, a string or []byte (sent as is with
// Content-Type application/json), or any value (JSON-encoded).
func (c *Client) Do(method, path string, body any) *Response {
	t := c.env.T
	t.Helper()
	var rdr io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			rdr = strings.NewReader(b)
		case []byte:
			rdr = bytes.NewReader(b)
		default:
			data, err := json.Marshal(b)
			if err != nil {
				t.Fatalf("testutil: marshal body: %v", err)
			}
			rdr = bytes.NewReader(data)
		}
	}
	if !strings.HasPrefix(path, "/api/") {
		path = "/api/v1" + path
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if !c.noCSRF && c.bearer == "" {
		req.Header.Set(httpapi.HeaderClient, httpapi.ClientWeb)
	}
	for k, vs := range c.headers {
		for _, v := range vs {
			req.Header.Set(k, v)
		}
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: httpapi.SessionCookieName, Value: c.cookie})
	}
	rec := httptest.NewRecorder()
	c.env.Handler.ServeHTTP(rec, req)
	res := &Response{t: t, Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes(), Method: method, Path: path}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == httpapi.SessionCookieName {
			if ck.MaxAge < 0 || ck.Value == "" {
				c.cookie = ""
			} else {
				c.cookie = ck.Value
			}
		}
	}
	return res
}

// Response is a recorded response.
type Response struct {
	t      testing.TB
	Status int
	Header http.Header
	Body   []byte
	Method string
	Path   string
}

// Expect fails the test unless the status is want.
func (r *Response) Expect(want int) *Response {
	r.t.Helper()
	if r.Status != want {
		r.t.Fatalf("%s %s: status %d, want %d; body: %s", r.Method, r.Path, r.Status, want, r.Body)
	}
	return r
}

// JSON decodes the body into v (fails the test on error).
func (r *Response) JSON(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		r.t.Fatalf("%s %s: decode body: %v; body: %s", r.Method, r.Path, err, r.Body)
	}
}

// Problem decodes a problem details body.
func (r *Response) Problem() httpapi.Problem {
	r.t.Helper()
	var p httpapi.Problem
	r.JSON(&p)
	return p
}

// ExpectProblem fails unless the response is a problem with status and type slug.
func (r *Response) ExpectProblem(status int, slug string) httpapi.Problem {
	r.t.Helper()
	r.Expect(status)
	if ct := r.Header.Get("Content-Type"); ct != "application/problem+json" {
		r.t.Fatalf("%s %s: content-type %q, want application/problem+json", r.Method, r.Path, ct)
	}
	p := r.Problem()
	if p.Slug() != slug {
		r.t.Fatalf("%s %s: problem type %q, want %q; body: %s", r.Method, r.Path, p.Type, slug, r.Body)
	}
	return p
}
