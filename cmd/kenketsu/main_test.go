package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/k-tkym/loveblood"
)

type errWriter struct{ failAfter int }

func (w *errWriter) Write(p []byte) (int, error) {
	if w.failAfter <= 0 {
		return 0, errors.New("write boom")
	}
	if len(p) > w.failAfter {
		n := w.failAfter
		w.failAfter = 0
		return n, errors.New("write boom")
	}
	w.failAfter -= len(p)
	return len(p), nil
}

const sampleCSV = "date,pressure_max,pressure_min,pulse,alt,gamma_gtp,total_protein,albumin,ag_ratio,cholesterol,glycoalbumin,red_blood_cell,hemoglobin,hematocrit,mcv,mch,mchc,white_blood_cell,platelet\n" +
	"2025/1/10,118,74,68,22,28,7.2,4.5,1.7,185,13.2,485,15.2,45,92,31,33.8,62,24.5\n"

func writeTempCSV(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kenketsu.csv")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func noEnv(string) string { return "" }

func TestRunValidation(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-nope"}, noEnv, &out, &errOut, loveblood.NewClient); code != 2 {
		t.Errorf("bad flag: exit = %d, want 2", code)
	}
	if code := run([]string{"-format", "foo"}, noEnv, &out, &errOut, loveblood.NewClient); code != 2 {
		t.Errorf("bad format: exit = %d, want 2", code)
	}
	if code := run([]string{"-sex", "foo"}, noEnv, &out, &errOut, loveblood.NewClient); code != 2 {
		t.Errorf("bad sex: exit = %d, want 2", code)
	}
	if code := run(nil, noEnv, &out, &errOut, loveblood.NewClient); code != 2 {
		t.Errorf("missing env: exit = %d, want 2", code)
	}
}

func TestRunInput(t *testing.T) {
	path := writeTempCSV(t, sampleCSV)
	for _, format := range []string{"csv", "json", "html"} {
		var out, errOut bytes.Buffer
		code := run([]string{"-input", path, "-format", format, "-sex", "female"},
			noEnv, &out, &errOut, loveblood.NewClient)
		if code != 0 {
			t.Errorf("format %s: exit = %d, stderr = %s", format, code, errOut.String())
		}
		if out.Len() == 0 {
			t.Errorf("format %s: no output", format)
		}
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"-input", filepath.Join(t.TempDir(), "missing.csv")},
		noEnv, &out, &errOut, loveblood.NewClient); code != 1 {
		t.Errorf("missing input: exit = %d, want 1", code)
	}

	bad := writeTempCSV(t, "\"unclosed\n")
	if code := run([]string{"-input", bad}, noEnv, &out, &errOut, loveblood.NewClient); code != 1 {
		t.Errorf("malformed input: exit = %d, want 1", code)
	}

	// Output write failures surface as exit 1.
	if code := run([]string{"-input", path}, noEnv, &errWriter{}, &errOut, loveblood.NewClient); code != 1 {
		t.Errorf("write failure: exit = %d, want 1", code)
	}
}

// mockServer stands in for ラブラッド for the login flow. Passwords:
// account "correct-password", record "1234".
func mockServer(t *testing.T, failRecords bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/Login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `<input type="hidden" name="com.salesforce.visualforce.ViewState" value="vs" />`+
				`<form id="Login:j_id78" action="/Login">`+
				`<input type="text" name="Login:j_id78:j_id80" />`+
				`<input type="password" name="Login:j_id78:j_id82" /></form>`)
			return
		}
		_ = r.ParseForm()
		if r.PostForm.Get("Login:j_id78:j_id82") != "correct-password" {
			fmt.Fprint(w, "login again")
			return
		}
		fmt.Fprintf(w, `<script>handleRedirect('http://%s/frontdoor.jsp');</script>`, r.Host)
	})
	mux.HandleFunc("/frontdoor.jsp", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/RecordLogin", func(w http.ResponseWriter, r *http.Request) {
		form := `<form id="RecordLogin:RecordLoginForm" action="/RecordLogin">` +
			`<input type="password" name="RecordLogin:RecordLoginForm:kenketsuPassword" /></form>`
		if r.Method == http.MethodGet {
			fmt.Fprint(w, form)
			return
		}
		_ = r.ParseForm()
		if r.PostForm.Get("RecordLogin:RecordLoginForm:kenketsuPassword") != "1234" {
			fmt.Fprint(w, form)
			return
		}
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/recordinspectionresult", func(w http.ResponseWriter, r *http.Request) {
		if failRecords {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Query().Get("id") == "" {
			fmt.Fprint(w, `<div class="mod-slider-column__slide-area">`+
				`<div data-id="id1"></div></div>`+
				`<div class="mod-slider-column__btn-area"></div>`)
			return
		}
		fmt.Fprint(w, `<input id="dataLabel0" type="hidden" value="2025/1/10" />`+
			`ALT（GPT）<ul><li class="v">22</li></ul>`+
			`<button class="mod-result-table__toggle-btn"></button>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestRunLoginFlow(t *testing.T) {
	srv := mockServer(t, false)
	newClient := func() *loveblood.Client {
		c := loveblood.NewClient()
		c.BaseURL = srv.URL
		return c
	}
	env := func(password, recordPassword string) func(string) string {
		return func(key string) string {
			switch key {
			case "KENKETSU_CODE":
				return "1234567890"
			case "KENKETSU_PASSWORD":
				return password
			case "KENKETSU_RECORD_PASSWORD":
				return recordPassword
			}
			return ""
		}
	}

	var out, errOut bytes.Buffer
	if code := run(nil, env("correct-password", "1234"), &out, &errOut, newClient); code != 0 {
		t.Fatalf("success: exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "2025/1/10") {
		t.Errorf("output = %q", out.String())
	}

	if code := run(nil, env("wrong", "1234"), &out, &errOut, newClient); code != 1 {
		t.Errorf("bad account password: exit = %d, want 1", code)
	}
	if code := run(nil, env("correct-password", "9999"), &out, &errOut, newClient); code != 1 {
		t.Errorf("bad record password: exit = %d, want 1", code)
	}
	// Write failure after a successful fetch.
	if code := run(nil, env("correct-password", "1234"), &errWriter{}, &errOut, newClient); code != 1 {
		t.Errorf("write failure: exit = %d, want 1", code)
	}
}

func TestRunRecordsFailure(t *testing.T) {
	srv := mockServer(t, true)
	newClient := func() *loveblood.Client {
		c := loveblood.NewClient()
		c.BaseURL = srv.URL
		return c
	}
	env := func(key string) string {
		switch key {
		case "KENKETSU_CODE":
			return "1234567890"
		case "KENKETSU_PASSWORD":
			return "correct-password"
		case "KENKETSU_RECORD_PASSWORD":
			return "1234"
		}
		return ""
	}
	var out, errOut bytes.Buffer
	if code := run(nil, env, &out, &errOut, newClient); code != 1 {
		t.Errorf("records failure: exit = %d, want 1 (stderr = %s)", code, errOut.String())
	}
}

func TestMainEntry(t *testing.T) {
	path := writeTempCSV(t, sampleCSV)
	oldArgs, oldExit := os.Args, exitFunc
	defer func() { os.Args, exitFunc = oldArgs, oldExit }()
	os.Args = []string{"kenketsu", "-input", path}
	var got int
	exitFunc = func(code int) { got = code }
	main()
	if got != 0 {
		t.Errorf("main exit = %d, want 0", got)
	}
}

func TestWriteCSVErrors(t *testing.T) {
	records := []loveblood.Record{{Date: "2025/1/10"}}
	if err := writeCSV(&errWriter{}, records); err == nil {
		t.Error("header write: expected error")
	}
	many := make([]loveblood.Record, 100)
	for i := range many {
		many[i].Date = "2025/1/10"
	}
	if err := writeCSV(&errWriter{failAfter: 300}, many); err == nil {
		t.Error("row write: expected error")
	}
	if err := writeCSV(&errWriter{failAfter: 100000}, records); err != nil {
		t.Errorf("successful write: %v", err)
	}
}

func TestReadCSVEdgeCases(t *testing.T) {
	if _, err := readCSV(strings.NewReader("")); err == nil {
		t.Error("empty: expected error")
	}
	if _, err := readCSV(strings.NewReader("\"unclosed\n")); err == nil {
		t.Error("malformed: expected error")
	}
	// Short rows, missing columns and non-numeric values yield nils.
	records, err := readCSV(strings.NewReader("date,alt\n2025/1/10,abc\n2025/2/10\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].ALT != nil || records[1].Date != "2025/2/10" {
		t.Errorf("records = %+v", records)
	}
	// No date column at all.
	records, err = readCSV(strings.NewReader("alt\n22\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Date != "" || records[0].ALT == nil {
		t.Errorf("records = %+v", records)
	}
}

func TestWriteHTMLEdgeCases(t *testing.T) {
	var b strings.Builder
	if err := writeHTML(&b, nil, "female"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "女性基準") || !strings.Contains(b.String(), "データなし") {
		t.Error("empty female chart missing expected text")
	}
	if err := writeHTML(&errWriter{}, nil, "male"); err == nil {
		t.Error("write failure: expected error")
	}
	// Single record with a flat (no-reference) metric exercises the
	// hi == lo and n <= 1 branches.
	pressure, alt, hb := 118.0, 22.0, 13.0
	b.Reset()
	records := []loveblood.Record{{Date: "2025/1/10", PressureMax: &pressure, ALT: &alt, Hemoglobin: &hb}}
	if err := writeHTML(&b, records, "male"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "基準 5–45") {
		t.Error("male ALT range missing")
	}
	b.Reset()
	if err := writeHTML(&b, records, "female"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "基準 11–14.8") {
		t.Error("female Hb range missing")
	}
}
