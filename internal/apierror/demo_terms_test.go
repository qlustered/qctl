package apierror

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
)

func demoTermsBody(version, url string) []byte {
	return fmt.Appendf(nil, `{"detail":{"msg":"This environment's demo terms must be accepted. Sign in again.",`+
		`"error_code":"DEMO_TERMS_REQUIRED","context":{"version":%q,"url":%q}}}`, version, url)
}

// After a terms version bump every older token is refused with a 401; the
// message has to say what to do, which is log in again and accept.
func TestDemoTermsRequiredOnARequestSaysToLogInAndAccept(t *testing.T) {
	err := HandleHTTPErrorFromBytes(http.StatusUnauthorized, demoTermsBody("2026-12", "https://demo.example.com/terms"), "request failed")

	if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
		t.Errorf("exit code = %d, want %d", code, qerrors.ExitUnauthorized)
	}
	msg := err.Error()
	for _, want := range []string{"Code: DEMO_TERMS_REQUIRED", "version 2026-12", "https://demo.example.com/terms", "`qctl auth login`"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Count(msg, "qctl auth login") != 1 {
		t.Errorf("message names `qctl auth login` more than once (a second, generic login hint?):\n%s", msg)
	}

	terms, ok := DemoTermsRequiredOf(fmt.Errorf("wrapped: %w", err))
	if !ok || terms.Version != "2026-12" || terms.URL != "https://demo.example.com/terms" {
		t.Errorf("DemoTermsRequiredOf = %+v, %v", terms, ok)
	}
}

func TestDemoTermsURLMustBeHTTP(t *testing.T) {
	for _, url := range []string{"javascript:alert(1)", "file:///etc/passwd", "not a url", "https://"} {
		err := HandleHTTPErrorFromBytes(http.StatusForbidden, demoTermsBody("v1", url), "token exchange failed")
		terms, ok := DemoTermsRequiredOf(err)
		if !ok || terms.Version != "v1" {
			t.Fatalf("%q: DemoTermsRequiredOf = %+v, %v", url, terms, ok)
		}
		if terms.URL != "" {
			t.Errorf("%q: URL kept as %q, want it dropped", url, terms.URL)
		}
		if strings.Contains(err.Error(), url) {
			t.Errorf("%q: the hint repeats the rejected URL:\n%s", url, err.Error())
		}
	}
}

func TestDemoTermsRequiredOfIgnoresOtherCodes(t *testing.T) {
	body := []byte(`{"detail":{"msg":"no","error_code":"AUTH_ERR_INVALID_TOKEN","context":{"version":"v1"}}}`)
	if _, ok := DemoTermsRequiredOf(HandleHTTPErrorFromBytes(http.StatusUnauthorized, body, "x")); ok {
		t.Error("DemoTermsRequiredOf matched AUTH_ERR_INVALID_TOKEN")
	}
}
