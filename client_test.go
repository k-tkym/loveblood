package loveblood

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mockSite is a minimal stand-in for ラブラッド: a Visualforce-shaped
// login form, a frontdoor redirect, a second password form, and record
// pages that show three donations at a time.
type mockSite struct {
	frontDoorVisits int
	loginPosts      []map[string][]string
}

const loginPage = `<html><body>
<input type="hidden" name="com.salesforce.visualforce.ViewState" value="vs-login" />
<form id="Login:j_id78" action="/Login" method="post">
<input type="text" name="Login:j_id78:j_id80" />
<input type="password" name="Login:j_id78:j_id82" />
<a onclick="jsfcljs(document.getElementById('Login:j_id78'),'Login:j_id78:j_id87,Login:j_id78:j_id87');return false">ログイン</a>
</form></body></html>`

const recordLoginPage = `<html><body>
<input type="hidden" name="com.salesforce.visualforce.ViewState" value="vs-record" />
<form id="RecordLogin:RecordLoginForm" action="/RecordLogin" method="post">
<input type="password" name="RecordLogin:RecordLoginForm:kenketsuPassword" />
<input type="submit" name="RecordLogin:RecordLoginForm:j_id40" value="確認" />
</form></body></html>`

// recordPage builds a recordinspectionresult page showing the given
// donations (dates and ALT values, aligned by position).
func recordPage(dates, alts []string) string {
	var b strings.Builder
	b.WriteString("<html><body>")
	for i, d := range dates {
		fmt.Fprintf(&b, `<input id="dataLabel%d" type="hidden" value="%s" />`, i, d)
	}
	b.WriteString(`<section>ALT（GPT）<ul>`)
	for _, a := range alts {
		fmt.Fprintf(&b, `<li class="value">%s</li>`, a)
	}
	b.WriteString(`</ul><button class="mod-result-table__toggle-btn"></button></section>`)
	b.WriteString("</body></html>")
	return b.String()
}

func (m *mockSite) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/Login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, loginPage)
			return
		}
		_ = r.ParseForm()
		m.loginPosts = append(m.loginPosts, r.PostForm)
		if r.PostForm.Get("Login:j_id78:j_id82") != "correct-password" {
			fmt.Fprint(w, loginPage) // re-rendered, no redirect
			return
		}
		fmt.Fprintf(w, `<script>SfdcApp.projectOneNavigator.handleRedirect('http://%s/frontdoor.jsp?sid=x');</script>`, r.Host)
	})
	mux.HandleFunc("/frontdoor.jsp", func(w http.ResponseWriter, _ *http.Request) {
		m.frontDoorVisits++
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/RecordLogin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, recordLoginPage)
			return
		}
		_ = r.ParseForm()
		if r.PostForm.Get("RecordLogin:RecordLoginForm:kenketsuPassword") != "1234" {
			fmt.Fprint(w, recordLoginPage) // failed: form comes back
			return
		}
		fmt.Fprint(w, `<html><body>記録ページへ</body></html>`)
	})
	mux.HandleFunc("/recordinspectionresult", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("id") {
		case "":
			// Slider lists newest first, with a duplicate and an
			// empty ID mixed in.
			fmt.Fprint(w, `<div class="mod-slider-column__slide-area">`+
				`<div data-id="id7"></div><div data-id="id7"></div>`+
				`<div data-id="id6"></div><div data-id="id5"></div>`+
				`<div data-id="id4"></div><div data-id="id3"></div>`+
				`<div data-id="id2"></div><div data-id="id1"></div>`+
				`<div data-id=""></div></div>`+
				`<div class="mod-slider-column__btn-area"></div>`)
		case "id1":
			fmt.Fprint(w, recordPage(
				[]string{"2025/1/10", "2025/2/10", "2025/10/1"},
				[]string{"20", "21", "22"}))
		case "id4":
			fmt.Fprint(w, recordPage(
				[]string{"2025/11/1", "2025/12/1", "2026/1/10"},
				[]string{"23", "24", "25"}))
		case "id7":
			// Last chunk overlaps the previous one; the duplicate
			// date must be deduplicated by Records.
			fmt.Fprint(w, recordPage(
				[]string{"2026/1/10", "2026/2/10"},
				[]string{"25", "26"}))
		default:
			http.NotFound(w, r)
		}
	})
	return mux
}

func newMockClient(t *testing.T) (*Client, *mockSite) {
	t.Helper()
	mock := &mockSite{}
	srv := httptest.NewServer(mock.handler())
	t.Cleanup(srv.Close)
	client := NewClient()
	client.BaseURL = srv.URL
	return client, mock
}

func TestLoginSuccess(t *testing.T) {
	client, mock := newMockClient(t)
	if err := client.Login(context.Background(), "1234567890", "correct-password"); err != nil {
		t.Fatal(err)
	}
	if mock.frontDoorVisits != 1 {
		t.Errorf("frontdoor visits = %d, want 1", mock.frontDoorVisits)
	}
	if len(mock.loginPosts) != 1 {
		t.Fatalf("login posts = %d, want 1", len(mock.loginPosts))
	}
	post := mock.loginPosts[0]
	if got := post["Login:j_id78:j_id80"]; len(got) != 1 || got[0] != "1234567890" {
		t.Errorf("donor code field = %v", got)
	}
	if got := post["com.salesforce.visualforce.ViewState"]; len(got) != 1 || got[0] != "vs-login" {
		t.Errorf("ViewState not carried into POST: %v", got)
	}
	if got := post["Login:j_id78:j_id87"]; len(got) != 1 {
		t.Errorf("submit field missing: %v", got)
	}
}

func TestLoginFailure(t *testing.T) {
	client, mock := newMockClient(t)
	err := client.Login(context.Background(), "1234567890", "wrong-password")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "login failed") {
		t.Errorf("error = %v", err)
	}
	if mock.frontDoorVisits != 0 {
		t.Errorf("frontdoor visits = %d, want 0", mock.frontDoorVisits)
	}
}

func TestLoginRecord(t *testing.T) {
	client, _ := newMockClient(t)
	if err := client.LoginRecord(context.Background(), "1234"); err != nil {
		t.Fatalf("correct password: %v", err)
	}
	if err := client.LoginRecord(context.Background(), "9999"); err == nil {
		t.Fatal("wrong password: expected error")
	} else if !strings.Contains(err.Error(), "record login failed") {
		t.Errorf("error = %v", err)
	}
}

func TestRecords(t *testing.T) {
	client, _ := newMockClient(t)
	records, err := client.Records(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// 7 donations, deduplicated and sorted by date (not string order:
	// "2025/10/1" comes after "2025/2/10").
	wantDates := []string{
		"2025/1/10", "2025/2/10", "2025/10/1", "2025/11/1",
		"2025/12/1", "2026/1/10", "2026/2/10",
	}
	if len(records) != len(wantDates) {
		t.Fatalf("got %d records: %+v", len(records), records)
	}
	for i, want := range wantDates {
		if records[i].Date != want {
			t.Errorf("records[%d].Date = %q, want %q", i, records[i].Date, want)
		}
	}
	if records[0].ALT == nil || *records[0].ALT != 20 {
		t.Errorf("first ALT = %v, want 20", records[0].ALT)
	}
	if records[6].ALT == nil || *records[6].ALT != 26 {
		t.Errorf("last ALT = %v, want 26", records[6].ALT)
	}
}

func TestFindPasswordForm(t *testing.T) {
	form, err := findPasswordForm(recordLoginPage)
	if err != nil {
		t.Fatal(err)
	}
	if form.passwordField != "RecordLogin:RecordLoginForm:kenketsuPassword" {
		t.Errorf("password field = %q", form.passwordField)
	}
	if form.hidden["com.salesforce.visualforce.ViewState"] != "vs-record" {
		t.Errorf("ViewState not merged: %v", form.hidden)
	}
	if _, err := findPasswordForm(`<html><body>no form here</body></html>`); err == nil {
		t.Error("expected error when no password form exists")
	}
	if _, err := findLoginForm(recordLoginPage); err == nil {
		t.Error("expected error when no login form exists")
	}
}

func TestExtractRecordIDsDeduplicates(t *testing.T) {
	page := `<div class="mod-slider-column__slide-area">` +
		`<div data-id="bbb"></div><div data-id="aaa"></div>` +
		`<div data-id="bbb"></div><div data-id="aaa"></div></div>` +
		`<div class="mod-slider-column__btn-area"></div>`
	ids := extractRecordIDs(page)
	if len(ids) != 2 || ids[0] != "bbb" || ids[1] != "aaa" {
		t.Errorf("ids = %v, want [bbb aaa]", ids)
	}
}

func TestSortRecords(t *testing.T) {
	records := []Record{
		{Date: "2025/10/1"},
		{Date: "2025/1/10"},
		{Date: "2026/2/10"},
		{Date: "2025/2/10"},
	}
	sortRecords(records)
	want := []string{"2025/1/10", "2025/2/10", "2025/10/1", "2026/2/10"}
	for i := range want {
		if records[i].Date != want[i] {
			t.Errorf("records[%d] = %q, want %q", i, records[i].Date, want[i])
		}
	}
}

func TestParseValue(t *testing.T) {
	cases := []struct {
		in   string
		want *float64
	}{
		{"24", f64(24)},
		{"25.6", f64(25.6)},
		{"1,234", f64(1234)},
		{" 68 ", f64(68)},
		{"", nil},
		{"-", nil},
		{"―", nil},
		{"abc", nil},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got := parseValue(tc.in)
			switch {
			case tc.want == nil && got != nil:
				t.Errorf("parseValue(%q) = %v, want nil", tc.in, *got)
			case tc.want != nil && got == nil:
				t.Errorf("parseValue(%q) = nil, want %v", tc.in, *tc.want)
			case tc.want != nil && *got != *tc.want:
				t.Errorf("parseValue(%q) = %v, want %v", tc.in, *got, *tc.want)
			}
		})
	}
}

func f64(v float64) *float64 { return &v }
