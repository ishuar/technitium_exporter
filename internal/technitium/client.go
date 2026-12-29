// Package technitium is a small client for the parts of the Technitium DNS
// Server HTTP API that the exporter reads.
//
// API reference:
// https://github.com/TechnitiumSoftware/DnsServer/blob/master/APIDOCS.md
package technitium

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// maxResponseBytes limits how much of a response is read. A last-hour
// statistics response is about 30 kB.
const maxResponseBytes = 16 << 20

// minuteFormat is the timestamp format of the start and end parameters.
const minuteFormat = "2006-01-02T15:04:05Z"

// ErrInvalidToken is returned when Technitium rejects the API token.
var ErrInvalidToken = errors.New("technitium rejected the API token")

// APIError is a response with a status other than "ok" or "invalid-token".
type APIError struct {
	Status  string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("technitium API status %q: %s", e.Status, e.Message)
}

// Client calls one Technitium DNS Server.
type Client struct {
	baseURL    string
	token      string
	userAgent  string
	httpClient *http.Client
}

// NewClient returns a client for the server at baseURL, for example
// "http://localhost:5380". The token is an API token of a user that may view
// the dashboard.
//
// Errors never repeat the URL, which may hold credentials.
func NewClient(baseURL, token, userAgent string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		// The parser error quotes the URL or parts of it, so it is dropped.
		return nil, errors.New("technitium URL is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("technitium URL must start with http:// or https://")
	}
	if u.Host == "" {
		return nil, errors.New("technitium URL has no host")
	}
	// Check the raw string: url.Parse drops an empty query ("?") or a bare
	// fragment ("#"), and either would corrupt the API paths appended later.
	if u.User != nil || strings.ContainsAny(baseURL, "?#") {
		return nil, errors.New("technitium URL must not contain credentials, a query string or a fragment")
	}
	if token == "" {
		return nil, errors.New("technitium API token is empty")
	}
	return &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		token:     token,
		userAgent: userAgent,
		httpClient: &http.Client{
			// No timeout here: every call takes a context with a deadline.
			//
			// Redirects are not followed. Go would repeat a redirected POST
			// as a GET without the form, and the token must not travel to
			// an address the operator did not configure.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Stats returns the dashboard statistics of the last hour, with one chart
// entry per minute and UTC labels.
func (c *Client) Stats(ctx context.Context) (*DashboardStats, error) {
	var out struct {
		Stats     *Summary `json:"stats"`
		MainChart *Chart   `json:"mainChartData"`
	}
	params := url.Values{"type": {"LastHour"}, "utc": {"true"}}
	if err := c.call(ctx, "/api/dashboard/stats/get", params, &out); err != nil {
		return nil, err
	}
	if out.Stats == nil {
		return nil, errors.New("technitium: statistics response has no stats object")
	}
	if out.MainChart == nil {
		return nil, errors.New("technitium: statistics response has no mainChartData object")
	}
	return &DashboardStats{Summary: *out.Stats, MainChart: *out.MainChart}, nil
}

// TopClients returns the clients with the most queries in the last hour.
func (c *Client) TopClients(ctx context.Context, limit int) ([]TopClient, error) {
	return c.topClients(ctx, url.Values{"type": {"LastHour"}}, limit)
}

// TopClientsForMinute returns the clients with the most queries in one
// minute. minuteEnd is the end of that minute, which is how Technitium labels
// it in the last-hour chart.
func (c *Client) TopClientsForMinute(ctx context.Context, minuteEnd time.Time, limit int) ([]TopClient, error) {
	stamp := minuteEnd.UTC().Format(minuteFormat)
	// A custom range includes both ends; start == end selects one minute.
	return c.topClients(ctx, url.Values{"type": {"Custom"}, "start": {stamp}, "end": {stamp}}, limit)
}

func (c *Client) topClients(ctx context.Context, params url.Values, limit int) ([]TopClient, error) {
	var out struct {
		TopClients *[]TopClient `json:"topClients"`
	}
	params.Set("statsType", "TopClients")
	params.Set("limit", strconv.Itoa(limit))
	if err := c.call(ctx, "/api/dashboard/stats/getTop", params, &out); err != nil {
		return nil, err
	}
	if out.TopClients == nil {
		return nil, errors.New("technitium: response has no topClients list")
	}
	return *out.TopClients, nil
}

// TopDomains returns the most queried domains of the last hour.
func (c *Client) TopDomains(ctx context.Context, limit int) ([]TopDomain, error) {
	var out struct {
		TopDomains *[]TopDomain `json:"topDomains"`
	}
	if err := c.topDomains(ctx, "TopDomains", limit, &out); err != nil {
		return nil, err
	}
	if out.TopDomains == nil {
		return nil, errors.New("technitium: response has no topDomains list")
	}
	return *out.TopDomains, nil
}

// TopBlockedDomains returns the most blocked domains of the last hour.
func (c *Client) TopBlockedDomains(ctx context.Context, limit int) ([]TopDomain, error) {
	var out struct {
		TopBlockedDomains *[]TopDomain `json:"topBlockedDomains"`
	}
	if err := c.topDomains(ctx, "TopBlockedDomains", limit, &out); err != nil {
		return nil, err
	}
	if out.TopBlockedDomains == nil {
		return nil, errors.New("technitium: response has no topBlockedDomains list")
	}
	return *out.TopBlockedDomains, nil
}

func (c *Client) topDomains(ctx context.Context, statsType string, limit int, out any) error {
	params := url.Values{
		"type":      {"LastHour"},
		"statsType": {statsType},
		"limit":     {strconv.Itoa(limit)},
	}
	return c.call(ctx, "/api/dashboard/stats/getTop", params, out)
}

// ServerInfo returns what the session details tell about the DNS server. A
// value Technitium did not report is left empty, and so is a start time that
// cannot be read.
//
// The session details are the only answer that holds the version without a
// permission beyond a valid token. Unlike the other calls, their fields are
// not inside a "response" object, and they repeat the API token; only the
// fields of ServerInfo are read.
func (c *Client) ServerInfo(ctx context.Context) (ServerInfo, error) {
	const path = "/api/user/session/get"
	got, err := c.post(ctx, path, nil)
	if err != nil {
		return ServerInfo{}, err
	}
	if len(got.Info) == 0 {
		return ServerInfo{}, nil
	}
	var info struct {
		Version string `json:"version"`
		// StartTime is decoded apart from the version, so that a time that
		// cannot be read does not cost the version.
		StartTime json.RawMessage `json:"uptimestamp"`
	}
	if err := json.Unmarshal(got.Info, &info); err != nil {
		return ServerInfo{}, fmt.Errorf("technitium: unexpected response format of %s: %w", path, err)
	}
	return ServerInfo{Version: info.Version, StartTime: startTime(info.StartTime)}, nil
}

// startTime reads the start time of the session details. It is the zero time
// when the value is missing or cannot be read. The decoding error is dropped
// on purpose: it quotes the value, and the session details repeat the token.
func startTime(raw json.RawMessage) time.Time {
	var started time.Time
	if err := json.Unmarshal(raw, &started); err != nil {
		return time.Time{}
	}
	return started
}

// CheckForUpdate asks Technitium whether a newer version exists. Technitium
// then requests its update server on the internet, so this is not a call to
// make on every scrape.
//
// Technitium answers "ok" without the versions when update checks are turned
// off in its settings, and when its own request failed. Both are errors here.
func (c *Client) CheckForUpdate(ctx context.Context) (*UpdateCheck, error) {
	var out struct {
		Enabled         *bool  `json:"dnsServerEnableCheckForUpdate"`
		UpdateAvailable bool   `json:"updateAvailable"`
		CurrentVersion  string `json:"currentVersion"`
		UpdateVersion   string `json:"updateVersion"`
	}
	if err := c.call(ctx, "/api/user/checkForUpdate", nil, &out); err != nil {
		return nil, err
	}
	if out.Enabled != nil && !*out.Enabled {
		return nil, errors.New("technitium: update checks are turned off in the server settings")
	}
	if out.CurrentVersion == "" || out.UpdateVersion == "" {
		return nil, errors.New("technitium: the server could not complete its update check")
	}
	return &UpdateCheck{
		UpdateAvailable: out.UpdateAvailable,
		CurrentVersion:  out.CurrentVersion,
		UpdateVersion:   out.UpdateVersion,
	}, nil
}

// answer is the part of an API answer that the client reads.
type answer struct {
	Status       string          `json:"status"`
	ErrorMessage string          `json:"errorMessage"`
	Response     json.RawMessage `json:"response"`
	// Info is part of the session details. It is beside the response object,
	// not inside it.
	Info json.RawMessage `json:"info"`
}

// call sends one API request and decodes the "response" object into out.
func (c *Client) call(ctx context.Context, path string, params url.Values, out any) error {
	got, err := c.post(ctx, path, params)
	if err != nil {
		return err
	}
	if len(got.Response) == 0 {
		return fmt.Errorf("technitium: response of %s has no response object", path)
	}
	if err := json.Unmarshal(got.Response, out); err != nil {
		return fmt.Errorf("technitium: unexpected response format of %s: %w", path, err)
	}
	return nil
}

// post sends one API request and returns the answer if its status is "ok".
//
// The token travels in the Authorization header, which Technitium 15 and
// later require, and as a form field, which older versions read. It is never
// part of the URL, so it cannot end up in an access log or in an error.
func (c *Client) post(ctx context.Context, path string, params url.Values) (*answer, error) {
	form := url.Values{}
	maps.Copy(form, params)
	form.Set("token", c.token)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("technitium: building request for %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("technitium: %s: %w", path, ctxErr)
		}
		// Transport errors can quote server-controlled text, such as a
		// malformed Location header; remove the token in case it is echoed.
		return nil, fmt.Errorf("technitium: %s", c.redact(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("technitium: %s returned HTTP status %d", path, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("technitium: reading response of %s: %w", path, err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("technitium: response of %s is larger than %d bytes", path, maxResponseBytes)
	}

	var got answer
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, fmt.Errorf("technitium: response of %s is not valid JSON: %w", path, err)
	}

	switch got.Status {
	case "ok":
		return &got, nil
	case "invalid-token":
		return nil, ErrInvalidToken
	default:
		// The message is server-controlled; remove the token in case it is echoed.
		return nil, &APIError{Status: got.Status, Message: c.redact(got.ErrorMessage)}
	}
}

// redact removes the token from server-controlled text: as written, and as
// %q quoting escapes it, once or nested, as Go's error messages do.
func (c *Client) redact(s string) string {
	token := c.token
	for range 3 {
		s = strings.ReplaceAll(s, token, "[REDACTED]")
		quoted := strconv.Quote(token)
		token = quoted[1 : len(quoted)-1]
	}
	return s
}
