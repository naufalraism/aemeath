package aemeath

import (
	"bytes"
	"context"
	"encoding"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// maxClientResponseBytes caps how much of a response the Go client will read.
const maxClientResponseBytes = 32 << 20

// Endpoint is a typed description of an API route. Share one Endpoint value
// between the server (Register) and the Go client (Call) to keep them in sync.
type Endpoint[In, Out any] struct {
	Method, Path string
}

// NewEndpoint creates an Endpoint.
func NewEndpoint[In, Out any](method, path string) Endpoint[In, Out] {
	return Endpoint[In, Out]{Method: method, Path: path}
}

// defaultHTTPClient has a timeout so the client never hangs forever
// if WithHTTPClient was not configured.
var defaultHTTPClient = &http.Client{Timeout: 30 * time.Second}

// Client calls Aemeath endpoints from Go.
type Client struct {
	// Set once by NewClient and its options and only read afterwards, so a
	// Client is safe for concurrent use. (Exported, they let code change the
	// base URL or the header map while requests read them, a data race.)
	baseURL    string
	httpClient *http.Client
	header     http.Header
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithHTTPClient replaces the underlying *http.Client.
func WithHTTPClient(h *http.Client) ClientOption { return func(c *Client) { c.httpClient = h } }

// WithHeader sets a header sent with every request.
func WithHeader(k, v string) ClientOption { return func(c *Client) { c.header.Set(k, v) } }

// NewClient creates a Client for the given base URL.
func NewClient(baseURL string, opts ...ClientOption) *Client {
	c := &Client{baseURL: baseURL, header: http.Header{}}
	for _, o := range opts {
		o(c)
	}
	return c
}

// BaseURL returns the base URL given to NewClient.
func (c *Client) BaseURL() string { return c.baseURL }

// Call sends the request described by the endpoint and decodes the response.
// A non-2xx response is returned as *HTTPError (with Errors set for validation failures).
// The answer of a route with the output Handled is not decoded: it may be anything.
func (e Endpoint[In, Out]) Call(ctx context.Context, c *Client, in In) (Out, error) {
	var out Out
	enc, err := encodeRequest(e.Method, e.Path, in)
	if err != nil {
		return out, err
	}
	target := strings.TrimRight(c.baseURL, "/") + enc.path
	if len(enc.query) > 0 {
		target += "?" + enc.query.Encode()
	}
	var rd io.Reader
	if enc.body != nil {
		rd = bytes.NewReader(enc.body)
	}
	req, err := http.NewRequestWithContext(ctx, e.Method, target, rd)
	if err != nil {
		return out, err
	}
	for k, vs := range c.header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	for k, vs := range enc.header {
		req.Header[k] = vs
	}
	for _, ck := range enc.cookies {
		req.AddCookie(ck)
	}
	if enc.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.httpClient
	if hc == nil {
		hc = defaultHTTPClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return out, err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxClientResponseBytes+1))
	if err != nil {
		return out, err
	}
	if len(data) > maxClientResponseBytes {
		return out, fmt.Errorf("aemeath: response exceeds %d bytes", maxClientResponseBytes)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		he := &HTTPError{}
		_ = json.Unmarshal(data, he)
		he.Code = res.StatusCode
		if he.Message == "" {
			he.Message = http.StatusText(res.StatusCode)
		}
		return out, he
	}
	if _, own := any(out).(Handled); !own && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return out, fmt.Errorf("aemeath: failed to decode response: %w", err)
		}
	}
	return out, nil
}

type encodedRequest struct {
	path    string
	query   url.Values
	header  http.Header
	cookies []*http.Cookie
	body    []byte
}

// formatParam renders a path/query/header/cookie value. Types implementing
// encoding.TextMarshaler (time.Time, UUID types, ...) use it, and a value it
// refuses has no text to send.
func formatParam(v reflect.Value) (string, error) {
	if v.CanInterface() {
		p := reflect.New(v.Type()) // has the methods of the value and of the pointer
		p.Elem().Set(v)
		if tm, ok := p.Interface().(encoding.TextMarshaler); ok {
			b, err := tm.MarshalText()
			return string(b), err
		}
	}
	// By kind, not fmt.Sprint: that asks String and Error, so time.Second
	// went out as "1s" and an enum as its name, which the server refuses.
	switch v.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits()), nil
	}
	return fmt.Sprint(v), nil
}

func badParam(src, name string, err error) error {
	return fmt.Errorf("aemeath: %s param %q: %w", src, name, err)
}

// encodeRequest splits the input into path, query, headers, cookies and body.
//
// Zero values of non-pointer parameters are treated as "not set" and omitted.
// Use a pointer (e.g. *bool, *int) to send an explicit zero value.
func encodeRequest(method, pattern string, in any) (encodedRequest, error) {
	enc := encodedRequest{path: openAPIPath(pattern), query: url.Values{}, header: http.Header{}}
	v := reflect.ValueOf(in)
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			v = reflect.Value{}
			break
		}
		v = v.Elem()
	}
	if !v.IsValid() {
		return enc, nil
	}
	if v.Kind() != reflect.Struct {
		if bodyMethod(method) {
			b, err := json.Marshal(v.Interface())
			enc.body = b
			return enc, err
		}
		return enc, nil
	}

	var paramNames []string
	for _, ff := range flatFields(v.Type()) {
		src, name := paramSource(ff.StructField)
		if src == "" {
			continue
		}
		paramNames = append(paramNames, jsonName(ff.StructField))
		fv, ok := fieldByPath(v, ff.Path, false)
		emptyPath := func() error {
			if strings.Contains(pattern, "{"+name+"...}") { // the rest of the address, which may be nothing
				enc.path = strings.ReplaceAll(enc.path, "{"+name+"}", "")
				return nil
			}
			return fmt.Errorf("aemeath: path param %q is empty", name)
		}
		if !ok {
			if src == "path" {
				if err := emptyPath(); err != nil {
					return enc, err
				}
			}
			continue
		}

		// Dereference pointers so the value is sent, not a memory address.
		// A nil pointer means "not set"; a non-nil pointer to a zero value is
		// an explicit value and is sent.
		raw := fv
		isPtr := fv.Kind() == reflect.Pointer
		nilPtr := false
		for raw.Kind() == reflect.Pointer {
			if raw.IsNil() {
				nilPtr = true
				break
			}
			raw = raw.Elem()
		}

		// Repeated query keys for slices: ?tag=a&tag=b
		if src == "query" && !nilPtr && raw.Kind() == reflect.Slice && !isBytes(raw.Type()) && !isTextType(raw.Type()) {
			for j := 0; j < raw.Len(); j++ {
				e := raw.Index(j)
				for e.Kind() == reflect.Pointer && !e.IsNil() {
					e = e.Elem()
				}
				if e.Kind() != reflect.Pointer { // nil: nothing to send
					s, err := formatParam(e)
					if err != nil {
						return enc, badParam(src, name, err)
					}
					enc.query.Add(name, s)
				}
			}
			continue
		}

		if nilPtr || (!isPtr && raw.IsZero()) {
			if src == "path" {
				if err := emptyPath(); err != nil {
					return enc, err
				}
			}
			continue
		}
		s, err := formatParam(raw)
		if err != nil {
			return enc, badParam(src, name, err)
		}
		switch src {
		case "path":
			if s == "" {
				if err := emptyPath(); err != nil {
					return enc, err
				}
				continue
			}
			if s == "." || s == ".." || s == "/" && !strings.Contains(pattern, "{"+name+"...}") {
				// Servers and proxies resolve the dots, also when encoded, and
				// net/http takes %2F for the end of the address, so the
				// request would reach another route than this one.
				return enc, fmt.Errorf("aemeath: path param %q cannot be %q", name, s)
			}
			enc.path = strings.ReplaceAll(enc.path, "{"+name+"}", url.PathEscape(s))
		case "query":
			enc.query.Set(name, s)
		case "header":
			enc.header.Set(name, s)
		case "cookie":
			ck := &http.Cookie{Name: name, Value: s}
			// net/http drops the bytes a cookie cannot carry (";", '"', "\\",
			// anything outside printable ASCII) and only logs it, so the
			// server would get another value. Refuse instead.
			if err := ck.Valid(); err != nil {
				return enc, fmt.Errorf("aemeath: cookie %q: value %q has characters a cookie cannot carry: %w", name, s, err)
			}
			enc.cookies = append(enc.cookies, ck)
		}
	}

	if bodyMethod(method) {
		b, err := json.Marshal(v.Interface())
		if err != nil {
			return enc, err
		}
		if len(paramNames) > 0 {
			var m map[string]json.RawMessage
			if json.Unmarshal(b, &m) == nil {
				for _, n := range paramNames {
					delete(m, n)
				}
				if b, err = json.Marshal(m); err != nil {
					return enc, err
				}
			}
		}
		enc.body = b
	}
	return enc, nil
}
