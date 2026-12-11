package loveblood

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// clientFor returns a Client pointed at a test server with the given
// handler.
func clientFor(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := NewClient()
	client.BaseURL = srv.URL
	return client
}

func statusHandler(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
}

func TestResolveActionInvalidURLs(t *testing.T) {
	c := NewClient()
	c.BaseURL = "%zz"
	if got := c.resolveAction("/Login"); got != "/Login" {
		t.Errorf("invalid base: resolveAction = %q", got)
	}
	c.BaseURL = defaultBaseURL
	if got := c.resolveAction("%zz"); got != "%zz" {
		t.Errorf("invalid action: resolveAction = %q", got)
	}
}

func TestGetPostInvalidURL(t *testing.T) {
	c := NewClient()
	if _, err := c.get(context.Background(), "\x7f"); err == nil {
		t.Error("get with control character: expected error")
	}
	if _, err := c.postForm(context.Background(), "\x7f", nil); err == nil {
		t.Error("postForm with control character: expected error")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read boom") }
func (errReader) Close() error             { return nil }

func TestDoErrors(t *testing.T) {
	c := NewClient()
	c.BaseURL = "http://example.invalid"

	c.HTTPClient.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return nil, errors.New("dial boom")
	})
	if _, err := c.get(context.Background(), c.BaseURL+"/"); err == nil {
		t.Error("transport error: expected error")
	}

	c.HTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       errReader{},
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})
	if _, err := c.get(context.Background(), c.BaseURL+"/"); err == nil {
		t.Error("body read error: expected error")
	}

	c.HTTPClient.Transport = nil
	client := clientFor(t, statusHandler(http.StatusInternalServerError, "boom"))
	if _, err := client.get(context.Background(), client.BaseURL+"/"); err == nil ||
		!strings.Contains(err.Error(), "status 500") {
		t.Errorf("status error = %v", err)
	}
}

func TestLoginErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("fetch login page", func(t *testing.T) {
		client := clientFor(t, statusHandler(http.StatusInternalServerError, "boom"))
		if err := client.Login(ctx, "1234567890", "pw"); err == nil ||
			!strings.Contains(err.Error(), "fetch login page") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("form not found", func(t *testing.T) {
		client := clientFor(t, statusHandler(http.StatusOK, "<html>changed</html>"))
		if err := client.Login(ctx, "1234567890", "pw"); err == nil ||
			!strings.Contains(err.Error(), "login form not found") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("post login", func(t *testing.T) {
		client := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				fmt.Fprint(w, loginPage)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		if err := client.Login(ctx, "1234567890", "pw"); err == nil ||
			!strings.Contains(err.Error(), "post login") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("visit frontdoor", func(t *testing.T) {
		client := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/Login" && r.Method == http.MethodGet:
				fmt.Fprint(w, loginPage)
			case r.URL.Path == "/Login":
				fmt.Fprintf(w, `<script>handleRedirect('http://%s/frontdoor.jsp');</script>`, r.Host)
			default:
				w.WriteHeader(http.StatusInternalServerError)
			}
		}))
		if err := client.Login(ctx, "1234567890", "pw"); err == nil ||
			!strings.Contains(err.Error(), "visit frontdoor") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestLoginRecordErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("fetch record login page", func(t *testing.T) {
		client := clientFor(t, statusHandler(http.StatusInternalServerError, "boom"))
		if err := client.LoginRecord(ctx, "1234"); err == nil ||
			!strings.Contains(err.Error(), "fetch record login page") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("form not found", func(t *testing.T) {
		client := clientFor(t, statusHandler(http.StatusOK, "<html>changed</html>"))
		if err := client.LoginRecord(ctx, "1234"); err == nil ||
			!strings.Contains(err.Error(), "password form not found") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("post record login", func(t *testing.T) {
		client := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				fmt.Fprint(w, recordLoginPage)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		if err := client.LoginRecord(ctx, "1234"); err == nil ||
			!strings.Contains(err.Error(), "post record login") {
			t.Errorf("error = %v", err)
		}
	})
}

const sliderPage = `<div class="mod-slider-column__slide-area">` +
	`<div data-id="id4"></div><div data-id="id3"></div>` +
	`<div data-id="id2"></div><div data-id="id1"></div></div>` +
	`<div class="mod-slider-column__btn-area"></div>`

func TestRecordIDsErrors(t *testing.T) {
	ctx := context.Background()

	client := clientFor(t, statusHandler(http.StatusInternalServerError, "boom"))
	if _, err := client.RecordIDs(ctx); err == nil ||
		!strings.Contains(err.Error(), "fetch record page") {
		t.Errorf("fetch error = %v", err)
	}

	client = clientFor(t, statusHandler(http.StatusOK, "<html>no slider</html>"))
	if _, err := client.RecordIDs(ctx); err == nil ||
		!strings.Contains(err.Error(), "no record IDs found") {
		t.Errorf("empty error = %v", err)
	}
}

func TestRecordsErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("record IDs", func(t *testing.T) {
		client := clientFor(t, statusHandler(http.StatusInternalServerError, "boom"))
		if _, err := client.Records(ctx); err == nil {
			t.Error("expected error")
		}
	})

	t.Run("detail fetch", func(t *testing.T) {
		client := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("id") == "" {
				fmt.Fprint(w, sliderPage)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		if _, err := client.Records(ctx); err == nil ||
			!strings.Contains(err.Error(), "fetch record detail") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("context cancelled during delay", func(t *testing.T) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		client := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("id") == "" {
				fmt.Fprint(w, sliderPage)
				return
			}
			// Cancel shortly after the first chunk is served;
			// the polite delay before the second chunk must abort.
			// (Cancelling synchronously would fail the in-flight
			// GET instead of the delay.)
			go func() {
				time.Sleep(50 * time.Millisecond)
				cancel()
			}()
			fmt.Fprint(w, recordPage([]string{"2025/1/10"}, []string{"20"}))
		}))
		if _, err := client.Records(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}
	})
}

func TestParseRecordPageEdgeCases(t *testing.T) {
	if got := ParseRecordPage("<html>no records</html>"); got != nil {
		t.Errorf("no dataLabel: got %v, want nil", got)
	}
	// A trailing empty dataLabel is dropped, keeping alignment.
	page := `<input id="dataLabel0" type="hidden" value="2025/1/10" />` +
		`<input id="dataLabel1" type="hidden" value="" />` +
		`ALT（GPT）<ul><li class="v">20</li><li class="v">99</li></ul>` +
		`<button class="mod-result-table__toggle-btn"></button>`
	records := ParseRecordPage(page)
	if len(records) != 1 || records[0].Date != "2025/1/10" {
		t.Fatalf("records = %+v", records)
	}
}

func TestParseFormsSkipsNamelessInputs(t *testing.T) {
	page := `<form id="f" action="/x">` +
		`<input type="text" />` +
		`<input type="password" name="pw" />` +
		`<input type="text" name="code" />` +
		`<input type="text" name="second" />` +
		`<input type="password" name="pw2" />` +
		`</form>`
	forms := parseForms(page)
	if len(forms) != 1 {
		t.Fatalf("forms = %d", len(forms))
	}
	if forms[0].textField != "code" || forms[0].passwordField != "pw" {
		t.Errorf("fields = %q / %q, want first of each", forms[0].textField, forms[0].passwordField)
	}
}

var _ io.Reader = errReader{}

func TestParseRecordPageAllFields(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<input id="dataLabel0" type="hidden" value="2025/1/10" />`)
	for _, field := range fieldLabels {
		b.WriteString(field.label)
		b.WriteString(`<ul><li class="v">1.5</li></ul>`)
		b.WriteString(`<button class="mod-result-table__toggle-btn"></button>`)
	}
	records := ParseRecordPage(b.String())
	if len(records) != 1 {
		t.Fatalf("records = %d", len(records))
	}
	r := records[0]
	for name, v := range map[string]*float64{
		"PressureMax": r.PressureMax, "PressureMin": r.PressureMin,
		"Pulse": r.Pulse, "ALT": r.ALT, "GammaGTP": r.GammaGTP,
		"TotalProtein": r.TotalProtein, "Albumin": r.Albumin,
		"AGRatio": r.AGRatio, "Cholesterol": r.Cholesterol,
		"Glycoalbumin": r.Glycoalbumin, "RedBloodCell": r.RedBloodCell,
		"Hemoglobin": r.Hemoglobin, "Hematocrit": r.Hematocrit,
		"MCV": r.MCV, "MCH": r.MCH, "MCHC": r.MCHC,
		"WhiteBloodCell": r.WhiteBloodCell, "Platelet": r.Platelet,
	} {
		if v == nil || *v != 1.5 {
			t.Errorf("%s = %v, want 1.5", name, v)
		}
	}
}

func TestWait(t *testing.T) {
	if err := wait(context.Background(), time.Millisecond); err != nil {
		t.Errorf("elapsed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
