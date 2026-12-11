package loveblood

import (
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Record is one donation's inspection results. Values are pointers so
// that a missing measurement (not every donation measures everything)
// is distinguishable from zero.
type Record struct {
	Date string `json:"date"` // as shown on the site, e.g. "2026/12/11"

	// 血圧・脈拍
	PressureMax *float64 `json:"pressure_max"` // 血圧（最高） mmHg
	PressureMin *float64 `json:"pressure_min"` // 血圧（最低） mmHg
	Pulse       *float64 `json:"pulse"`        // 脈拍 bpm

	// 生化学検査 (7 items)
	ALT          *float64 `json:"alt"`           // ALT（GPT） IU/L
	GammaGTP     *float64 `json:"gamma_gtp"`     // γ-GTP IU/L
	TotalProtein *float64 `json:"total_protein"` // 総蛋白 TP g/dL
	Albumin      *float64 `json:"albumin"`       // アルブミン ALB g/dL
	AGRatio      *float64 `json:"ag_ratio"`      // アルブミン対グロブリン比 A/G
	Cholesterol  *float64 `json:"cholesterol"`   // コレステロール CHOL mg/dL
	Glycoalbumin *float64 `json:"glycoalbumin"`  // グリコアルブミン GA %

	// 血球計数検査 (8 items)
	RedBloodCell   *float64 `json:"red_blood_cell"`   // 赤血球数 RBC 10^4/µL
	Hemoglobin     *float64 `json:"hemoglobin"`       // ヘモグロビン量 Hb g/dL
	Hematocrit     *float64 `json:"hematocrit"`       // ヘマトクリット値 Ht %
	MCV            *float64 `json:"mcv"`              // 平均赤血球容積 MCV fL
	MCH            *float64 `json:"mch"`              // 平均赤血球ヘモグロビン量 MCH pg
	MCHC           *float64 `json:"mchc"`             // 平均赤血球ヘモグロビン濃度 MCHC %
	WhiteBloodCell *float64 `json:"white_blood_cell"` // 白血球数 WBC 10^2/µL
	Platelet       *float64 `json:"platelet"`         // 血小板数 PLT 10^4/µL
}

type fieldLabel struct {
	label string
	set   func(*Record, *float64)
	re    *regexp.Regexp
}

// fieldLabels maps a Record field to the label the site prints for it.
// The full-width space in some labels is part of the site's markup.
var fieldLabels = func() []fieldLabel {
	labels := []fieldLabel{
		{"血圧（最高）", func(r *Record, v *float64) { r.PressureMax = v }, nil},
		{"血圧（最低）", func(r *Record, v *float64) { r.PressureMin = v }, nil},
		{"脈拍", func(r *Record, v *float64) { r.Pulse = v }, nil},
		{"ALT（GPT）", func(r *Record, v *float64) { r.ALT = v }, nil},
		{"γ-GTP", func(r *Record, v *float64) { r.GammaGTP = v }, nil},
		{"総蛋白　TP", func(r *Record, v *float64) { r.TotalProtein = v }, nil},
		{"アルブミン　ALB", func(r *Record, v *float64) { r.Albumin = v }, nil},
		{"アルブミン対グロブリン比　A/G", func(r *Record, v *float64) { r.AGRatio = v }, nil},
		{"コレステロール　CHOL", func(r *Record, v *float64) { r.Cholesterol = v }, nil},
		{"グリコアルブミン　GA", func(r *Record, v *float64) { r.Glycoalbumin = v }, nil},
		{"赤血球数　RBC", func(r *Record, v *float64) { r.RedBloodCell = v }, nil},
		{"ヘモグロビン量　Hb", func(r *Record, v *float64) { r.Hemoglobin = v }, nil},
		{"ヘマトクリット値　Ht", func(r *Record, v *float64) { r.Hematocrit = v }, nil},
		{"平均赤血球容積　MCV", func(r *Record, v *float64) { r.MCV = v }, nil},
		{"平均赤血球ヘモグロビン量　MCH", func(r *Record, v *float64) { r.MCH = v }, nil},
		{"平均赤血球ヘモグロビン濃度　MCHC", func(r *Record, v *float64) { r.MCHC = v }, nil},
		{"白血球数　WBC", func(r *Record, v *float64) { r.WhiteBloodCell = v }, nil},
		{"血小板数　PLT", func(r *Record, v *float64) { r.Platelet = v }, nil},
	}
	for i := range labels {
		// The label must not be preceded by ・ : the section heading
		// 「血圧・脈拍」 would otherwise match the 脈拍 row and return
		// the blood-pressure values instead.
		labels[i].re = regexp.MustCompile(`(?s)(?:^|[^・])` +
			regexp.QuoteMeta(labels[i].label) + `(.*?)mod-result-table__toggle-btn`)
	}
	return labels
}()

var (
	dataLabelRe = regexp.MustCompile(`<input id="dataLabel\d" type="hidden" value="([^"]*)" />`)
	liRe        = regexp.MustCompile(`<li class="[^"]*">([^<]*)</li>`)
)

// ParseRecordPage extracts the (up to three) donations shown on one
// recordinspectionresult page. Exported so callers can parse pages
// they fetched themselves.
func ParseRecordPage(page string) []Record {
	// The site encodes Japanese labels as numeric character references;
	// decode once so labels can be matched as plain text.
	page = html.UnescapeString(page)

	dates := dataLabelRe.FindAllStringSubmatch(page, -1)
	if len(dates) == 0 {
		return nil
	}
	// The page can carry an extra empty dataLabel; keep positions for
	// value alignment but drop dateless records at the end.
	records := make([]Record, len(dates))
	for i, d := range dates {
		records[i].Date = strings.TrimSpace(d[1])
	}

	for _, field := range fieldLabels {
		values := extractFieldValues(page, field.re)
		for i := range records {
			if i < len(values) {
				field.set(&records[i], parseValue(values[i]))
			}
		}
	}

	kept := records[:0]
	for _, r := range records {
		if r.Date != "" {
			kept = append(kept, r)
		}
	}
	return kept
}

// extractFieldValues returns the per-donation values listed under one
// label. Each result row ends at its toggle button; the values for the
// (up to) three donations are the <li> items before it.
func extractFieldValues(page string, re *regexp.Regexp) []string {
	m := re.FindStringSubmatch(page)
	if m == nil {
		return nil
	}
	var values []string
	for _, li := range liRe.FindAllStringSubmatch(m[1], -1) {
		values = append(values, strings.TrimSpace(li[1]))
	}
	return values
}

func parseValue(s string) *float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" || s == "-" || s == "―" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

func sortRecords(records []Record) {
	// Dates are not zero-padded ("2013/1/10"), so parse before sorting.
	parse := func(s string) time.Time {
		t, _ := time.Parse("2006/1/2", s)
		return t
	}
	sort.Slice(records, func(i, j int) bool {
		return parse(records[i].Date).Before(parse(records[j].Date))
	})
}
