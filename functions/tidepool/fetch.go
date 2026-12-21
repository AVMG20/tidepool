package tidepool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const maxFetchBody = 5 << 20

// FetchResponse is the answer to Context.Fetch.
type FetchResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"-"`
}

// JSON decodes the response body into v.
func (r *FetchResponse) JSON(v any) error {
	return json.Unmarshal(r.Body, v)
}

// Text returns the response body as a string.
func (r *FetchResponse) Text() string {
	return string(r.Body)
}

// OK reports whether the status is 2xx.
func (r *FetchResponse) OK() bool {
	return r.Status >= 200 && r.Status < 300
}

// Fetch makes an outbound HTTP request. body may be nil, a string, []byte,
// or any value to send as JSON. It times out with the function.
func (c *Context) Fetch(method, rawURL string, body any, headers map[string]string) (*FetchResponse, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("fetch: %q is not an http or https URL", rawURL)
	}

	var reader io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	case []byte:
		reader = bytes.NewReader(b)
	default:
		encoded, err := json.Marshal(b)
		if err != nil {
			return nil, fmt.Errorf("fetch: encoding body: %w", err)
		}
		reader = bytes.NewReader(encoded)
		contentType = "application/json"
	}

	req, err := http.NewRequestWithContext(c.ctx, strings.ToUpper(method), u.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", "Tidepool-Functions/1")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	res, err := c.fetch.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, maxFetchBody))
	if err != nil {
		return nil, fmt.Errorf("fetch: reading body: %w", err)
	}
	out := &FetchResponse{Status: res.StatusCode, Headers: map[string]string{}, Body: data}
	for k := range res.Header {
		out.Headers[k] = res.Header.Get(k)
	}
	return out, nil
}
