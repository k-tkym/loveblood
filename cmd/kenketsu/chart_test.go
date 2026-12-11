package main

import (
	"strings"
	"testing"

	"github.com/k-tkym/loveblood"
)

func f(v float64) *float64 { return &v }

func TestWriteHTML(t *testing.T) {
	records := []loveblood.Record{
		{Date: "2025/1/10", ALT: f(20), PressureMax: f(130)},
		{Date: "2025/2/10", ALT: f(60), PressureMax: f(140)},
	}
	var b strings.Builder
	if err := writeHTML(&b, records, "male"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"<!DOCTYPE html>", "献血記録 2025/1/10 〜 2025/2/10（2回）",
		"ALT（GPT）", "基準 5–45", "<polyline", "<rect",
		"データなし", // metrics without data
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if strings.Contains(out, "<script") {
		t.Error("output must not contain JavaScript")
	}
}

func TestReadCSVRoundTrip(t *testing.T) {
	records := []loveblood.Record{
		{Date: "2025/1/10", ALT: f(20.5), Pulse: f(70)},
		{Date: "2025/2/10", ALT: f(60)},
	}
	var b strings.Builder
	if err := writeCSV(&b, records); err != nil {
		t.Fatal(err)
	}
	got, err := readCSV(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(records) {
		t.Fatalf("got %d records, want %d", len(got), len(records))
	}
	if got[0].Date != "2025/1/10" || *got[0].ALT != 20.5 || *got[0].Pulse != 70 {
		t.Errorf("first record = %+v", got[0])
	}
	if got[1].Pulse != nil {
		t.Errorf("missing pulse should be nil, got %v", *got[1].Pulse)
	}
}
