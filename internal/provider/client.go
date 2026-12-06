package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type client struct {
	baseURL *url.URL
	email   string
	token   string
	http    *http.Client
}

func newClient(rawURL, email, token string) (*client, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("jira URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return &client{
		baseURL: u,
		email:   email,
		token:   token,
		http: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("Jira API returned HTTP %d: %s", e.Status, e.Body)
}

func (c *client) request(ctx context.Context, method, path string, query url.Values, input, output any) error {
	u := *c.baseURL
	u.RawPath = strings.TrimRight(u.EscapedPath(), "/") + "/rest/api/3" + path
	var err error
	u.Path, err = url.PathUnescape(u.RawPath)
	if err != nil {
		return fmt.Errorf("invalid Jira request path: %w", err)
	}
	u.RawQuery = query.Encode()
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return fmt.Errorf("encode Jira request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return fmt.Errorf("create Jira request: %w", err)
	}
	req.SetBasicAuth(c.email, c.token)
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send Jira request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if readErr != nil {
			return fmt.Errorf("read Jira error response (HTTP %d): %w", resp.StatusCode, readErr)
		}
		return &apiError{Status: resp.StatusCode, Body: string(b)}
	}
	if output != nil {
		if err := json.NewDecoder(resp.Body).Decode(output); err != nil {
			return fmt.Errorf("decode Jira response: %w", err)
		}
	}
	return nil
}

func notFound(err error) bool {
	e, ok := err.(*apiError)
	return ok && e.Status == http.StatusNotFound
}
