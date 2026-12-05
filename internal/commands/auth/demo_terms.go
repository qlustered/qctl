package auth

import (
	"errors"
	"fmt"
	"io"

	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/auth"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/terminal"
)

// exchangeAcceptingDemoTerms calls exchange with no accepted demo terms
// version. Each time it fails with DEMO_TERMS_REQUIRED, the user is shown the
// terms and asked in the terminal to accept them, and exchange is called
// again with the version accepted. Any other result is returned as is.
func exchangeAcceptingDemoTerms(
	out io.Writer,
	exchange func(acceptedVersion string) (*auth.CLIExchangeResponse, error),
) (*auth.CLIExchangeResponse, error) {
	accepted := ""
	for {
		resp, err := exchange(accepted)
		terms, ok := apierror.DemoTermsRequiredOf(err)
		if !ok {
			return resp, err
		}
		if accepted, err = acceptDemoTerms(out, err, terms, accepted); err != nil {
			return nil, err
		}
	}
}

// acceptDemoTerms shows terms and asks the user to accept them. It returns the
// accepted version, or refusal when terms name no version or the version sent
// was already this one. A decline wraps cmdutil.ErrDeclined; stdin that is not
// a terminal is bad usage.
func acceptDemoTerms(out io.Writer, refusal error, terms apierror.DemoTerms, sent string) (string, error) {
	if terms.Version == "" || terms.Version == sent {
		return "", refusal
	}
	if sent != "" {
		fmt.Fprintln(out, "\nThe demo terms have changed. Read the new version and accept again.")
	}
	version := terminal.Sanitize(terms.Version)
	fmt.Fprintln(out, "\nDemo terms")
	fmt.Fprintln(out, "This is a demo environment. Do not upload real personal or customer data.")
	if terms.URL != "" {
		fmt.Fprintf(out, "Read the demo terms: %s\n", terminal.Sanitize(terms.URL))
	}
	fmt.Fprintf(out, "Version %s\n\n", version)

	nonInteractive := "this environment's demo terms must be accepted before qctl can log in, " +
		"and only an answer typed in a terminal accepts them: run `qctl auth login` in your own terminal"
	err := cmdutil.ConfirmInTerminal(out, fmt.Sprintf("Accept the demo terms, version %s?", version), nonInteractive)
	if errors.Is(err, cmdutil.ErrDeclined) {
		return "", fmt.Errorf("%w: the demo terms were not accepted, so no CLI session was created", err)
	}
	if err != nil {
		return "", err
	}
	return terms.Version, nil
}
