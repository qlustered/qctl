package apierror

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/url"
)

// CodeDemoTermsRequired refuses a CLI token exchange (403) until the demo
// terms are accepted, and refuses a request whose token predates the current
// terms version (401).
const CodeDemoTermsRequired = "DEMO_TERMS_REQUIRED"

// DemoTerms is the context a DEMO_TERMS_REQUIRED error carries.
type DemoTerms struct {
	// Version is the current terms version; an exchange accepts it by sending
	// it back as accepted_demo_terms_version.
	Version string `json:"version"`
	// URL is where the terms are published. Empty unless it is an http or
	// https URL.
	URL string `json:"url"`
}

// DemoTermsRequiredOf returns the terms of the DEMO_TERMS_REQUIRED error in
// err's chain, and whether there is one.
func DemoTermsRequiredOf(err error) (DemoTerms, bool) {
	var opErr *OperationalError
	if !stderrors.As(err, &opErr) || opErr.ErrorCode != CodeDemoTermsRequired {
		return DemoTerms{}, false
	}
	return demoTermsOf(opErr), true
}

func demoTermsOf(e *OperationalError) DemoTerms {
	var terms DemoTerms
	if json.Unmarshal(e.Context, &terms) != nil {
		return DemoTerms{}
	}
	if u, err := url.Parse(terms.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		terms.URL = ""
	}
	return terms
}

func demoTermsRequiredHint(e *OperationalError) string {
	terms := demoTermsOf(e)
	which := "This environment's demo terms"
	switch {
	case terms.Version != "" && terms.URL != "":
		which = fmt.Sprintf("This environment's demo terms (version %s, %s)", terms.Version, terms.URL)
	case terms.Version != "":
		which = fmt.Sprintf("This environment's demo terms (version %s)", terms.Version)
	}
	return which + " must be accepted. Ask the user to run `qctl auth login` in their own terminal and accept them there, then re-run this command."
}
