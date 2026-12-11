package loveblood

import (
	"os"
	"testing"
)

// The login page fixture is a trimmed copy of the real page structure
// (component IDs as of 2026-12; the parser must not depend on them).
func TestFindLoginForm(t *testing.T) {
	page, err := os.ReadFile("testdata/login.html")
	if err != nil {
		t.Fatal(err)
	}
	form, err := findLoginForm(string(page))
	if err != nil {
		t.Fatal(err)
	}
	if form.id != "Login:j_id78" {
		t.Errorf("form id = %q", form.id)
	}
	if form.textField != "Login:j_id78:j_id80" {
		t.Errorf("text field = %q", form.textField)
	}
	if form.passwordField != "Login:j_id78:j_id82" {
		t.Errorf("password field = %q", form.passwordField)
	}
	if form.submitField != "Login:j_id78:j_id87" {
		t.Errorf("submit field = %q", form.submitField)
	}
	if form.hidden["com.salesforce.visualforce.ViewState"] == "" {
		t.Error("ViewState hidden field not captured")
	}
}

func TestExtractRecordIDs(t *testing.T) {
	page := `<div class="mod-slider-column__slide-area">
		<div data-id="ccc"></div><div data-id="bbb"></div>
		<div data-id="aaa"></div><div data-id=""></div>
	</div><div class="mod-slider-column__btn-area"></div>
	<div data-id="outside"></div>`
	ids := extractRecordIDs(page)
	want := []string{"ccc", "bbb", "aaa"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v", ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("ids[%d] = %q, want %q", i, ids[i], want[i])
		}
	}
}

func TestParseRecordPage(t *testing.T) {
	page, err := os.ReadFile("testdata/record.html")
	if err != nil {
		t.Fatal(err)
	}
	records := ParseRecordPage(string(page))
	if len(records) != 3 {
		t.Fatalf("got %d records", len(records))
	}
	latest := records[0]
	if latest.Date != "2026/12/11" {
		t.Errorf("date = %q", latest.Date)
	}
	if latest.PressureMax == nil || *latest.PressureMax != 128 {
		t.Errorf("pressure_max = %v", latest.PressureMax)
	}
	// The 「血圧・脈拍」 section heading must not shadow the 脈拍 row.
	if latest.Pulse == nil || *latest.Pulse != 68 {
		t.Errorf("pulse = %v", latest.Pulse)
	}
	if latest.ALT == nil || *latest.ALT != 24 {
		t.Errorf("alt = %v", latest.ALT)
	}
	if latest.Platelet == nil || *latest.Platelet != 25.6 {
		t.Errorf("platelet = %v", latest.Platelet)
	}
	// Third donation has no glycoalbumin measurement.
	if records[2].Glycoalbumin != nil {
		t.Errorf("glycoalbumin = %v, want nil", records[2].Glycoalbumin)
	}
}

func TestResolveAction(t *testing.T) {
	c := NewClient()
	cases := []struct{ name, in, want string }{
		{"relative", "/Login", "https://www.kenketsu.jp/Login"},
		{"broken scheme", "https//www.kenketsu.jp/RecordLogin?refURL=x", "https://www.kenketsu.jp/RecordLogin?refURL=x"},
		{"absolute", "https://www.kenketsu.jp/RecordLogin", "https://www.kenketsu.jp/RecordLogin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.resolveAction(tc.in); got != tc.want {
				t.Errorf("resolveAction(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
