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

func main() {
	format := flag.String("format", "csv", "output format: csv, json or html")
	input := flag.String("input", "", "read records from this CSV file instead of logging in")
	sex := flag.String("sex", "male", "reference ranges for -format html: male or female")
	flag.Parse()

	// Validate before any network access: a typo here should not
	// cost a login and a full scrape.
	switch *format {
	case "csv", "json", "html":
	default:
		fmt.Fprintf(os.Stderr, "unknown format %q\n", *format)
		os.Exit(2)
	}
	switch *sex {
	case "male", "female":
	default:
		fmt.Fprintf(os.Stderr, "unknown sex %q (male or female)\n", *sex)
		os.Exit(2)
	}

	if *input != "" {
		f, err := os.Open(*input)
		if err != nil {
			fatal(err)
		}
		defer f.Close()
		records, err := readCSV(f)
		if err != nil {
			fatal(err)
		}
		output(*format, *sex, records)
		return
	}

	code := os.Getenv("KENKETSU_CODE")
	password := os.Getenv("KENKETSU_PASSWORD")
	recordPassword := os.Getenv("KENKETSU_RECORD_PASSWORD")
	if code == "" || password == "" || recordPassword == "" {
		fmt.Fprintln(os.Stderr, "set KENKETSU_CODE, KENKETSU_PASSWORD and KENKETSU_RECORD_PASSWORD")
		os.Exit(2)
	}

	ctx := context.Background()
	client := loveblood.NewClient()
	if err := client.Login(ctx, code, password); err != nil {
		fatal(err)
	}
	if err := client.LoginRecord(ctx, recordPassword); err != nil {
		fatal(err)
	}
	records, err := client.Records(ctx)
	if err != nil {
		fatal(err)
	}
	output(*format, *sex, records)
}

func output(format, sex string, records []loveblood.Record) {
	switch format {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(records); err != nil {
			fatal(err)
		}
	case "csv":
		if err := writeCSV(os.Stdout, records); err != nil {
			fatal(err)
		}
	case "html":
		if err := writeHTML(os.Stdout, records, sex); err != nil {
			fatal(err)
		}
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "kenketsu:", err)
	os.Exit(1)
}

func writeCSV(out io.Writer, records []loveblood.Record) error {
	w := csv.NewWriter(out)
	if err := w.Write([]string{
		"date", "pressure_max", "pressure_min", "pulse",
		"alt", "gamma_gtp", "total_protein", "albumin", "ag_ratio",
		"cholesterol", "glycoalbumin",
		"red_blood_cell", "hemoglobin", "hematocrit", "mcv", "mch",
		"mchc", "white_blood_cell", "platelet",
	}); err != nil {
		return err
	}
	for _, r := range records {
		if err := w.Write([]string{
			r.Date,
			num(r.PressureMax), num(r.PressureMin), num(r.Pulse),
			num(r.ALT), num(r.GammaGTP), num(r.TotalProtein),
			num(r.Albumin), num(r.AGRatio), num(r.Cholesterol),
			num(r.Glycoalbumin),
			num(r.RedBloodCell), num(r.Hemoglobin), num(r.Hematocrit),
			num(r.MCV), num(r.MCH), num(r.MCHC),
			num(r.WhiteBloodCell), num(r.Platelet),
		}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// readCSV parses the CSV format writeCSV produces, keyed by header name.
func readCSV(r io.Reader) ([]loveblood.Record, error) {
	rows, err := csv.NewReader(r).ReadAll()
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
		if len(row) == 0 {
			continue
		}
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
