package loveblood

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

// vfForm is a Salesforce Visualforce form discovered in a page. Field
// names carry generated component IDs (Login:j_id78:j_id80 and the
// like) that change whenever the page is revised, so nothing here is
// hard-coded beyond the shape of the form.
type vfForm struct {
	id            string
	action        string
	hidden        map[string]string
	textField     string // first text input, if any
	passwordField string // first password input, if any
	submitField   string // jsfcljs command-link parameter, if any
}

func (f *vfForm) hiddenValues() url.Values {
	values := url.Values{}
	for name, value := range f.hidden {
		values.Set(name, value)
	}
	return values
}

var (
	formRe  = regexp.MustCompile(`(?s)<form\s+([^>]*)>(.*?)</form>`)
	inputRe = regexp.MustCompile(`<input\s+([^>]*?)/?>`)
	attrRe  = regexp.MustCompile(`([\w:-]+)="([^"]*)"`)
	// jsfcljs(document.getElementById('Login:j_id78'),'Login:j_id78:j_id87,Login:j_id78:j_id87',...)
	jsfcljsRe = regexp.MustCompile(`jsfcljs\(document\.getElementById\('([^']+)'\)\s*,\s*'([^']+)'`)
)

func parseAttrs(s string) map[string]string {
	attrs := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		attrs[m[1]] = html.UnescapeString(m[2])
	}
	return attrs
}

func parseForms(page string) []*vfForm {
	// Visualforce renders the ViewState hidden inputs once per page,
	// outside every form; its JS moves them into whichever form is
	// submitted. Collect them page-wide and merge into each form.
	pageHidden := map[string]string{}
	for _, im := range inputRe.FindAllStringSubmatch(page, -1) {
		ia := parseAttrs(im[1])
		if ia["type"] == "hidden" && strings.HasPrefix(ia["name"], "com.salesforce.") {
			pageHidden[ia["name"]] = ia["value"]
		}
	}

	// Command-link submit parameters, keyed by form ID.
	submitByForm := map[string]string{}
	for _, m := range jsfcljsRe.FindAllStringSubmatch(page, -1) {
		// The parameter string is "name,value" pairs joined by commas;
		// the first name is the button that was clicked.
		if name, _, ok := strings.Cut(m[2], ","); ok {
			if _, exists := submitByForm[m[1]]; !exists {
				submitByForm[m[1]] = name
			}
		}
	}

	var forms []*vfForm
	for _, m := range formRe.FindAllStringSubmatch(page, -1) {
		attrs := parseAttrs(m[1])
		form := &vfForm{
			id:     attrs["id"],
			action: attrs["action"],
			hidden: map[string]string{},
		}
		for _, im := range inputRe.FindAllStringSubmatch(m[2], -1) {
			ia := parseAttrs(im[1])
			name := ia["name"]
			if name == "" {
				continue
			}
			switch ia["type"] {
			case "hidden":
				form.hidden[name] = ia["value"]
			case "text":
				if form.textField == "" {
					form.textField = name
				}
			case "password":
				if form.passwordField == "" {
					form.passwordField = name
				}
			case "submit":
				if form.submitField == "" {
					form.submitField = name
				}
			}
		}
		for name, value := range pageHidden {
			if _, exists := form.hidden[name]; !exists {
				form.hidden[name] = value
			}
		}
		if form.submitField == "" {
			form.submitField = submitByForm[form.id]
		}
		forms = append(forms, form)
	}
	return forms
}

// findLoginForm returns the form holding both the donor-code text input
// and the password input.
func findLoginForm(page string) (*vfForm, error) {
	for _, form := range parseForms(page) {
		if form.textField != "" && form.passwordField != "" {
			return form, nil
		}
	}
	return nil, fmt.Errorf("login form not found (page layout changed?)")
}

// findPasswordForm returns the first form holding a password input.
func findPasswordForm(page string) (*vfForm, error) {
	for _, form := range parseForms(page) {
		if form.passwordField != "" {
			return form, nil
		}
	}
	return nil, fmt.Errorf("password form not found (page layout changed?)")
}
