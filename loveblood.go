// Package loveblood is an unofficial client for the Japanese Red Cross
// blood-donation web service 「ラブラッド」 (https://www.kenketsu.jp/).
//
// It logs in with a donor code and password, passes the second
// record-viewing password check, and scrapes the full donation history
// (blood pressure, pulse, biochemistry and blood-count results), which
// the official site only ever shows three donations at a time.
//
// Homage to https://qiita.com/rana_kualu/items/38df213f5e30326a81a8
// (the PHP original). Unlike the original, form field names are
// discovered from the page at runtime instead of being hard-coded,
// because the site's Visualforce component IDs (j_idNN) change
// whenever the page is revised.
package loveblood

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const defaultBaseURL = "https://www.kenketsu.jp"

// Client is a ラブラッド session. Create one with NewClient, then call
// Login and LoginRecord before fetching records.
type Client struct {
	HTTPClient *http.Client
	BaseURL    string
}

// NewClient returns a Client with a cookie jar, which the Salesforce
// Visualforce session handling requires.
func NewClient() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		HTTPClient: &http.Client{
			Jar:     jar,
			Timeout: 60 * time.Second,
		},
		BaseURL: defaultBaseURL,
	}
}

// resolveAction turns a form action into an absolute URL. Visualforce
// sometimes emits a broken absolute action ("https//www.kenketsu.jp/…",
// missing the colon), which url.Parse would treat as a relative path.
func (c *Client) resolveAction(action string) string {
	for _, scheme := range []string{"https", "http"} {
		if strings.HasPrefix(action, scheme+"//") {
			action = scheme + "://" + strings.TrimPrefix(action, scheme+"//")
			break
		}
	}
	base, err := url.Parse(c.BaseURL + "/")
	if err != nil {
		return action
	}
	ref, err := url.Parse(action)
	if err != nil {
		return action
	}
	return base.ResolveReference(ref).String()
}

func (c *Client) get(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	return c.do(req)
}

func (c *Client) postForm(ctx context.Context, rawURL string, values url.Values) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL,
		strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

func (c *Client) do(req *http.Request) (string, error) {
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; loveblood-go)")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s %s: status %d", req.Method, req.URL.Path, resp.StatusCode)
	}
	return string(body), nil
}

// Login signs in with the 10-digit donor code （献血者コード, printed on
// the donor card) and the account password.
func (c *Client) Login(ctx context.Context, donorCode, password string) error {
	page, err := c.get(ctx, c.BaseURL+"/Login?startURL=%2F")
	if err != nil {
		return fmt.Errorf("fetch login page: %w", err)
	}
	form, err := findLoginForm(page)
	if err != nil {
		return err
	}

	values := form.hiddenValues()
	values.Set(form.id, form.id)
	values.Set(form.textField, donorCode)
	values.Set(form.passwordField, password)
	if form.submitField != "" {
		values.Set(form.submitField, form.submitField)
	}

	body, err := c.postForm(ctx, c.resolveAction(form.action), values)
	if err != nil {
		return fmt.Errorf("post login: %w", err)
	}

	// On success Salesforce answers with a JS redirect to frontdoor.jsp.
	// The session only sticks after that URL is visited once.
	frontDoor := extractFrontDoorURL(body)
	if frontDoor == "" {
		return fmt.Errorf("login failed: no frontdoor redirect (wrong donor code or password?)")
	}
	if _, err := c.get(ctx, frontDoor); err != nil {
		return fmt.Errorf("visit frontdoor: %w", err)
	}
	return nil
}

var frontDoorRe = regexp.MustCompile(`handleRedirect\('([^']+)'\)`)

func extractFrontDoorURL(body string) string {
	m := frontDoorRe.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.ReplaceAll(m[1], `\/`, "/")
}

// LoginRecord passes the second authentication that guards the donation
// records. The record password is different from the account password.
func (c *Client) LoginRecord(ctx context.Context, recordPassword string) error {
	page, err := c.get(ctx, c.BaseURL+"/RecordLogin")
	if err != nil {
		return fmt.Errorf("fetch record login page: %w", err)
	}
	form, err := findPasswordForm(page)
	if err != nil {
		return err
	}

	values := form.hiddenValues()
	values.Set(form.id, form.id)
	values.Set(form.passwordField, recordPassword)
	if form.submitField != "" {
		values.Set(form.submitField, form.submitField)
	}

	action := c.resolveAction(form.action)
	if !strings.Contains(action, "?") {
		action += "?refURL=" + url.QueryEscape(c.BaseURL+"/")
	}
	body, err := c.postForm(ctx, action, values)
	if err != nil {
		return fmt.Errorf("post record login: %w", err)
	}
	// A failed attempt re-renders the password form; success moves on.
	if _, err := findPasswordForm(body); err == nil && strings.Contains(body, "RecordLogin") {
		return fmt.Errorf("record login failed: password form returned (wrong record password?)")
	}
	return nil
}

// RecordIDs returns the IDs of all donations that have inspection
// results, oldest first.
func (c *Client) RecordIDs(ctx context.Context) ([]string, error) {
	page, err := c.get(ctx, c.BaseURL+"/recordinspectionresult")
	if err != nil {
		return nil, fmt.Errorf("fetch record page: %w", err)
	}
	ids := extractRecordIDs(page)
	if len(ids) == 0 {
		return nil, fmt.Errorf("no record IDs found (not logged in to records?)")
	}
	// The slider lists newest first; reverse to chronological order.
	for i, j := 0, len(ids)-1; i < j; i, j = i+1, j-1 {
		ids[i], ids[j] = ids[j], ids[i]
	}
	return ids, nil
}

var (
	sliderAreaRe = regexp.MustCompile(`(?s)mod-slider-column__slide-area(.*?)mod-slider-column__btn-area`)
	dataIDRe     = regexp.MustCompile(`data-id="([^"]+)"`)
)

func extractRecordIDs(page string) []string {
	area := page
	if m := sliderAreaRe.FindStringSubmatch(page); m != nil {
		area = m[1]
	}
	seen := map[string]bool{}
	var ids []string
	for _, m := range dataIDRe.FindAllStringSubmatch(area, -1) {
		if m[1] != "" && !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	return ids
}

// Records fetches the full donation history, oldest first. The site
// shows three donations per page, so this walks the history three at
// a time. A short delay between requests keeps the load polite.
func (c *Client) Records(ctx context.Context) ([]Record, error) {
	ids, err := c.RecordIDs(ctx)
	if err != nil {
		return nil, err
	}
	byDate := map[string]Record{}
	for i := 0; i < len(ids); i += 3 {
		if i > 0 {
			if err := wait(ctx, 500*time.Millisecond); err != nil {
				return nil, err
			}
		}
		page, err := c.get(ctx, c.BaseURL+"/recordinspectionresult?id="+url.QueryEscape(ids[i]))
		if err != nil {
			return nil, fmt.Errorf("fetch record detail: %w", err)
		}
		for _, rec := range ParseRecordPage(page) {
			byDate[rec.Date] = rec
		}
	}
	records := make([]Record, 0, len(byDate))
	for _, rec := range byDate {
		records = append(records, rec)
	}
	sortRecords(records)
	return records, nil
}

// wait sleeps for d, aborting early if ctx is cancelled.
func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
