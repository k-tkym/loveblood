// Command kenketsu dumps the full ラブラッド donation history as CSV
// (default), JSON, or a standalone HTML chart page (-format html).
// With -input it reads a CSV file in the same format instead of
// logging in, e.g. to chart a previously exported history.
//
// Credentials come from the environment, never from flags, so they do
// not end up in shell history or process listings:
//
//	KENKETSU_CODE             10-digit donor code （献血者コード）
//	KENKETSU_PASSWORD         account password
//	KENKETSU_RECORD_PASSWORD  record-viewing password （献血記録確認用）
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/k-tkym/loveblood"
)

// exitFunc is os.Exit, indirected so tests can cover main.
var exitFunc = os.Exit

func main() {
	exitFunc(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, loveblood.NewClient))
}

// run is main with its dependencies injected, so tests can drive the
// whole CLI (including the login flow against a mock server) without
// a subprocess. It returns the process exit code.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer,
	newClient func() *loveblood.Client) int {
	fs := flag.NewFlagSet("kenketsu", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "csv", "output format: csv, json or html")
	input := fs.String("input", "", "read records from this CSV file instead of logging in")
	sex := fs.String("sex", "male", "reference ranges for -format html: male or female")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	// Validate before any network access: a typo here should not
	// cost a login and a full scrape.
	switch *format {
	case "csv", "json", "html":
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	switch *sex {
	case "male", "female":
	default:
		fmt.Fprintf(stderr, "unknown sex %q (male or female)\n", *sex)
		return 2
	}

	fail := func(err error) int {
		fmt.Fprintln(stderr, "kenketsu:", err)
		return 1
	}

	if *input != "" {
		f, err := os.Open(*input)
		if err != nil {
			return fail(err)
		}
		defer func() { _ = f.Close() }()
		records, err := readCSV(f)
		if err != nil {
			return fail(err)
		}
		if err := output(stdout, *format, *sex, records); err != nil {
			return fail(err)
		}
		return 0
	}

	code := getenv("KENKETSU_CODE")
	password := getenv("KENKETSU_PASSWORD")
	recordPassword := getenv("KENKETSU_RECORD_PASSWORD")
	if code == "" || password == "" || recordPassword == "" {
		fmt.Fprintln(stderr, "set KENKETSU_CODE, KENKETSU_PASSWORD and KENKETSU_RECORD_PASSWORD")
		return 2
	}

	ctx := context.Background()
	client := newClient()
	if err := client.Login(ctx, code, password); err != nil {
		return fail(err)
	}
	if err := client.LoginRecord(ctx, recordPassword); err != nil {
		return fail(err)
	}
	records, err := client.Records(ctx)
	if err != nil {
		return fail(err)
	}
	if err := output(stdout, *format, *sex, records); err != nil {
		return fail(err)
	}
	return 0
}

func output(stdout io.Writer, format, sex string, records []loveblood.Record) error {
	switch format {
	case "json":
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(records)
	case "csv":
		return writeCSV(stdout, records)
	default: // "html"; format is validated in run
		return writeHTML(stdout, records, sex)
	}
}

func writeCSV(out io.Writer, records []loveblood.Record) error {
	w := csv.NewWriter(out)
	// csv.Writer buffers internally and reports write failures via
	// Flush/Error, not from Write.
	_ = w.Write([]string{
		"date", "pressure_max", "pressure_min", "pulse",
		"alt", "gamma_gtp", "total_protein", "albumin", "ag_ratio",
		"cholesterol", "glycoalbumin",
		"red_blood_cell", "hemoglobin", "hematocrit", "mcv", "mch",
		"mchc", "white_blood_cell", "platelet",
	})
	for _, r := range records {
		_ = w.Write([]string{
			r.Date,
			num(r.PressureMax), num(r.PressureMin), num(r.Pulse),
			num(r.ALT), num(r.GammaGTP), num(r.TotalProtein),
			num(r.Albumin), num(r.AGRatio), num(r.Cholesterol),
			num(r.Glycoalbumin),
			num(r.RedBloodCell), num(r.Hemoglobin), num(r.Hematocrit),
			num(r.MCV), num(r.MCH), num(r.MCHC),
			num(r.WhiteBloodCell), num(r.Platelet),
		})
	}
	w.Flush()
	return w.Error()
}

// readCSV parses the CSV format writeCSV produces, keyed by header name.
func readCSV(r io.Reader) ([]loveblood.Record, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1 // tolerate short rows from hand-edited CSVs
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty CSV")
	}
	col := map[string]int{}
	for i, name := range rows[0] {
		col[name] = i
	}
	get := func(row []string, name string) *float64 {
		i, ok := col[name]
		if !ok || i >= len(row) || row[i] == "" {
			return nil
		}
		v, err := strconv.ParseFloat(row[i], 64)
		if err != nil {
			return nil
		}
		return &v
	}
	var records []loveblood.Record
	for _, row := range rows[1:] {
		rec := loveblood.Record{
			PressureMax:    get(row, "pressure_max"),
			PressureMin:    get(row, "pressure_min"),
			Pulse:          get(row, "pulse"),
			ALT:            get(row, "alt"),
			GammaGTP:       get(row, "gamma_gtp"),
			TotalProtein:   get(row, "total_protein"),
			Albumin:        get(row, "albumin"),
			AGRatio:        get(row, "ag_ratio"),
			Cholesterol:    get(row, "cholesterol"),
			Glycoalbumin:   get(row, "glycoalbumin"),
			RedBloodCell:   get(row, "red_blood_cell"),
			Hemoglobin:     get(row, "hemoglobin"),
			Hematocrit:     get(row, "hematocrit"),
			MCV:            get(row, "mcv"),
			MCH:            get(row, "mch"),
			MCHC:           get(row, "mchc"),
			WhiteBloodCell: get(row, "white_blood_cell"),
			Platelet:       get(row, "platelet"),
		}
		if i, ok := col["date"]; ok && i < len(row) {
			rec.Date = row[i]
		}
		records = append(records, rec)
	}
	return records, nil
}

func num(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}
