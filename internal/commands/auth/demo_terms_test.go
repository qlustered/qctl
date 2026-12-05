package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	qauth "github.com/qlustered/qctl/internal/auth"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const demoTermsURL = "https://demo.example.com/terms"

// demoTermsRefusal writes capi's 403 DEMO_TERMS_REQUIRED for a CLI exchange.
func demoTermsRefusal(w http.ResponseWriter, version string) {
	testutil.RespondJSON(w, http.StatusForbidden, map[string]any{
		"detail": map[string]any{
			"msg":        "This environment's demo terms must be accepted before signing in.",
			"error_code": "DEMO_TERMS_REQUIRED",
			"context":    map[string]any{"version": version, "url": demoTermsURL},
		},
	})
}

// demoTermsExchange serves POST path as a gated exchange: it refuses until the
// request's accepted_demo_terms_version is current(), and records every
// version it was sent ("" for none).
type demoTermsExchange struct {
	mu      sync.Mutex
	sent    []string
	current func(call int) string
}

func (d *demoTermsExchange) register(t *testing.T, mock *testutil.MockAPIServer, path, orgID string) {
	t.Helper()
	mock.RegisterHandler("POST", path, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AcceptedDemoTermsVersion *string `json:"accepted_demo_terms_version"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode exchange request: %v", err)
		}
		sent := ""
		if body.AcceptedDemoTermsVersion != nil {
			sent = *body.AcceptedDemoTermsVersion
		}
		d.mu.Lock()
		d.sent = append(d.sent, sent)
		current := d.current(len(d.sent))
		d.mu.Unlock()
		if sent != current {
			demoTermsRefusal(w, current)
			return
		}
		testutil.RespondJSON(w, http.StatusOK, qauth.CLIExchangeResponse{
			AccessToken: "cli-token", TokenType: "Bearer", ExpiresIn: 3600, OrganizationID: orgID,
		})
	})
}

func (d *demoTermsExchange) versionsSent() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.sent...)
}

const demoTermsVersion = "2026-11"

// alwaysCurrent makes demoTermsVersion the current version on every call.
func alwaysCurrent(int) string { return demoTermsVersion }

// answerPrompts feeds answers to the confirmation prompts one line per prompt.
func answerPrompts(t *testing.T, answers string) {
	t.Helper()
	cmdutil.SetReader(iotest.OneByteReader(strings.NewReader(answers)))
	t.Cleanup(cmdutil.ResetReader)
}

type demoTermsLogin struct {
	out, errOut bytes.Buffer
	serverURL   string
	err         error
}

// runDemoTermsLogin runs a login against a mock whose exchange is served by
// handler.
func runDemoTermsLogin(t *testing.T, handler func(*testutil.MockAPIServer)) *demoTermsLogin {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	t.Cleanup(env.SetEnv("PATH", ""))

	cfg := env.SetupConfigWithOrg(mock.Server.URL, "", loginOrgID)
	mockKindeDeviceFlow(mock, "")
	mockUsersMe(mock)
	handler(mock)

	run := &demoTermsLogin{serverURL: mock.Server.URL}
	cmdCtx := &cmdutil.CommandContext{Config: cfg, ServerURL: mock.Server.URL}
	run.err = performOAuthLogin(context.Background(), &run.out, &run.errOut, cmdCtx, mock.Server.URL, "test-client-id", "", true)
	return run
}

func (d *demoTermsExchange) serve(t *testing.T) func(*testutil.MockAPIServer) {
	return func(mock *testutil.MockAPIServer) { d.register(t, mock, "/api/auth/cli/exchange", loginOrgID) }
}

func TestLogin_AcceptingTheDemoTermsResendsTheExchangeWithTheirVersion(t *testing.T) {
	answerPrompts(t, "y\n")
	gx := &demoTermsExchange{current: alwaysCurrent}

	run := runDemoTermsLogin(t, gx.serve(t))
	out, errOut := &run.out, &run.errOut
	if run.err != nil {
		t.Fatalf("login error = %v; stdout: %q stderr: %q", run.err, out.String(), errOut.String())
	}
	if got := gx.versionsSent(); len(got) != 2 || got[0] != "" || got[1] != "2026-11" {
		t.Fatalf("accepted_demo_terms_version sent = %q, want [\"\" \"2026-11\"]", got)
	}
	for _, want := range []string{demoTermsURL, "Version 2026-11", "Do not upload real personal or customer data", "Successfully logged in"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(errOut.String(), "DEMO_TERMS_REQUIRED") {
		t.Errorf("stderr reports the refusal the prompt answered:\n%s", errOut.String())
	}
}

func TestLogin_DecliningTheDemoTermsStoresNothing(t *testing.T) {
	answerPrompts(t, "n\n")
	gx := &demoTermsExchange{current: alwaysCurrent}

	run := runDemoTermsLogin(t, gx.serve(t))
	out, err := &run.out, run.err
	if !errors.Is(err, cmdutil.ErrDeclined) {
		t.Fatalf("login error = %v, want it to wrap ErrDeclined", err)
	}
	if code := qerrors.GetExitCode(err); code != qerrors.ExitGenericError {
		t.Errorf("exit code = %d, want %d", code, qerrors.ExitGenericError)
	}
	if got := gx.versionsSent(); len(got) != 1 {
		t.Errorf("exchange calls = %q, want one: a decline must not resend", got)
	}
	if !strings.Contains(out.String(), demoTermsURL) {
		t.Errorf("stdout lacks the terms URL:\n%s", out.String())
	}
	endpointKey, _ := config.NormalizeEndpointKey(run.serverURL)
	if _, err := qauth.NewCredentialStore(true).Retrieve(endpointKey, loginOrgID); err == nil {
		t.Error("a credential was stored after the terms were declined")
	}
}

func TestLogin_DemoTermsCannotBeAcceptedWithoutATerminal(t *testing.T) {
	cmdutil.ResetReader() // stdin under go test is not a terminal
	gx := &demoTermsExchange{current: alwaysCurrent}

	err := runDemoTermsLogin(t, gx.serve(t)).err
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d (err %v), want %d", code, err, qerrors.ExitBadUsage)
	}
	if got := gx.versionsSent(); len(got) != 1 {
		t.Errorf("exchange calls = %q, want one", got)
	}
}

func TestLogin_DemoTermsChangedWhileAcceptingAsksAgain(t *testing.T) {
	answerPrompts(t, "y\ny\n")
	gx := &demoTermsExchange{current: func(call int) string {
		if call == 1 {
			return "v1"
		}
		return "v2"
	}}

	run := runDemoTermsLogin(t, gx.serve(t))
	out, errOut := &run.out, &run.errOut
	if run.err != nil {
		t.Fatalf("login error = %v; stdout: %q stderr: %q", run.err, out.String(), errOut.String())
	}
	if got := gx.versionsSent(); len(got) != 3 || got[1] != "v1" || got[2] != "v2" {
		t.Fatalf("accepted_demo_terms_version sent = %q, want [\"\" \"v1\" \"v2\"]", got)
	}
	if !strings.Contains(out.String(), "The demo terms have changed") {
		t.Errorf("stdout does not say the terms changed:\n%s", out.String())
	}
}

// A refusal naming the very version just accepted is returned, not asked
// about again: asking would loop for as long as the user kept saying yes.
func TestLogin_DemoTermsRefusedForTheAcceptedVersionIsReturned(t *testing.T) {
	answerPrompts(t, "y\ny\n")
	var calls int
	var mu sync.Mutex
	run := runDemoTermsLogin(t, func(mock *testutil.MockAPIServer) {
		mock.RegisterHandler("POST", "/api/auth/cli/exchange", func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			calls++
			mu.Unlock()
			demoTermsRefusal(w, "v1")
		})
	})
	if code := qerrors.GetExitCode(run.err); code != qerrors.ExitUnauthorized {
		t.Fatalf("exit code = %d (err %v), want %d", code, run.err, qerrors.ExitUnauthorized)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Errorf("exchange calls = %d, want 2", calls)
	}
}

func TestSwitchOrg_OpsAcceptingTheDemoTermsResendsTheExchangeWithTheirVersion(t *testing.T) {
	env := testutil.NewTestEnv(t)
	defer env.Cleanup()
	mock := testutil.NewMockAPIServer()
	defer mock.Close()
	defer env.SetEnv("PATH", "")()
	defer env.SetEnv("QCTL_KINDE_HOST", mock.Server.URL)()
	defer env.SetEnv("QCTL_KINDE_CLIENT_ID", "test-client-id")()
	answerPrompts(t, "y\n")

	setupSwitchOrgConfig(t, mock.Server.URL)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupCredential(endpointKey, switchOrgCurrentOrgID, "test-token")
	mock.RegisterHandler("GET", "/api/orgs/"+switchOrgCurrentOrgID+"/users/me", mockMyUser(t, "ops"))
	mock.RegisterHandler("GET", "/api/orgs/"+switchOrgTargetOrgID+"/users/me", mockMyUser(t, "ops"))
	mockKindeDeviceFlow(mock, "kinde-id-token")
	gx := &demoTermsExchange{current: alwaysCurrent}
	gx.register(t, mock, "/api/auth/cli/ops/exchange", switchOrgTargetOrgID)

	cmd := setupSwitchOrgTestCommand()
	cmd.SetArgs([]string{"auth", "switch-org", switchOrgTargetOrgID})
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v; output: %s", err, buf.String())
	}
	if got := gx.versionsSent(); len(got) != 2 || got[0] != "" || got[1] != "2026-11" {
		t.Fatalf("accepted_demo_terms_version sent = %q, want [\"\" \"2026-11\"]", got)
	}
}
