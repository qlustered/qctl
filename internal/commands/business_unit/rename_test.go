package business_unit //nolint:revive // Package path matches the command group's noun.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
)

const (
	testOrgID = "b2c3d4e5-f6a7-8901-bcde-f23456789012"
	unitsPath = "/api/orgs/" + testOrgID + "/business-units"
)

func testUnit(n int, code, name string) business_units.Unit {
	return business_units.Unit{
		ID:             uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n)),
		Code:           code,
		Name:           name,
		OrganizationID: uuid.MustParse(testOrgID),
		CreatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		UpdatedAt:      time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
	}
}

// setupRename serves the organization's units in one page and answers a
// rename of any of them, recording each rename's body.
func setupRename(t *testing.T) (*testutil.MockAPIServer, *[]string) {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	units := []business_units.Unit{testUnit(1, "AVI", "Aviation"), testUnit(4, "MAR", "Marine")}
	total := len(units)
	mock.RegisterHandler("GET", unitsPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, business_units.Page{Results: units, TotalRows: &total})
	})
	var bodies []string
	for _, unit := range units {
		mock.RegisterHandler("PATCH", unitsPath+"/"+unit.ID.String(), func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(raw))
			var body struct{ Name string }
			_ = json.Unmarshal(raw, &body)
			renamed := unit
			renamed.Name = body.Name
			testutil.RespondJSON(w, http.StatusOK, renamed)
		})
	}
	return mock, &bodies
}

func runBusinessUnit(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	rootCmd := &cobra.Command{Use: "qctl", SilenceUsage: true, SilenceErrors: true}
	rootCmd.PersistentFlags().String("server", "", "API server URL")
	rootCmd.PersistentFlags().String("user", "", "User email")
	rootCmd.PersistentFlags().StringP("output", "o", "table", "output format")
	rootCmd.PersistentFlags().Bool("allow-plaintext-secrets", false, "")
	rootCmd.PersistentFlags().Bool("allow-insecure-http", false, "")
	rootCmd.PersistentFlags().CountP("verbose", "v", "")
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		return cmdutil.ValidateOutputFormat(cmd)
	}
	rootCmd.AddCommand(NewCommand())
	cmdutil.TypeArgsErrors(rootCmd)
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	rootCmd.SetArgs(append([]string{"business-unit"}, args...))
	err := rootCmd.Execute()
	return out.String(), errOut.String(), err
}

func patches(mock *testutil.MockAPIServer) int {
	n := 0
	for _, request := range mock.Requests() {
		if strings.HasPrefix(request, "PATCH ") {
			n++
		}
	}
	return n
}

func TestRenameByCode(t *testing.T) {
	_, bodies := setupRename(t)

	stdout, _, err := runBusinessUnit(t, "rename", "MAR", " Marine and Energy ")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if stdout != "business-unit/MAR renamed\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if len(*bodies) != 1 || (*bodies)[0] != `{"name":"Marine and Energy"}` {
		t.Errorf("bodies = %v", *bodies)
	}
}

func TestRenameByIDPrintsTheManifest(t *testing.T) {
	setupRename(t)

	stdout, stderr, err := runBusinessUnit(t, "rename", "0193c0de-0000-7000-8000-000000000001", "Aerospace", "-o", "json")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	var m business_units.Manifest
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout)
	}
	if m.Kind != business_units.Kind || m.Metadata.Code != "AVI" || m.Spec.Name != "Aerospace" {
		t.Errorf("manifest = %+v", m)
	}
	if !strings.Contains(stderr, "business-unit/AVI renamed") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRenameToTheCurrentNameSendsNothing(t *testing.T) {
	mock, _ := setupRename(t)

	stdout, _, err := runBusinessUnit(t, "rename", "MAR", "Marine")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if stdout != "business-unit/MAR unchanged\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if n := patches(mock); n != 0 {
		t.Errorf("sent %d PATCH requests, want none", n)
	}

	stdout, _, err = runBusinessUnit(t, "rename", "MAR", "Marine", "-o", "name")
	if err != nil || stdout != "business-unit/0193c0de-0000-7000-8000-000000000004\n" {
		t.Errorf("-o name: stdout = %q, err = %v", stdout, err)
	}
}

// Another organization's unit is not in this organization's list, so it is
// as unknown as a code nobody has.
func TestRenameUnknownUnitExits3(t *testing.T) {
	for _, ref := range []string{"NOPE", "0193c0de-0000-7000-8000-999999999999", "not-a-uuid"} {
		t.Run(ref, func(t *testing.T) {
			mock, _ := setupRename(t)
			_, _, err := runBusinessUnit(t, "rename", ref, "Marine")
			if got := qerrors.GetExitCode(err); got != qerrors.ExitNotFound {
				t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitNotFound, err)
			}
			if !strings.Contains(err.Error(), ref) {
				t.Errorf("error does not name %q: %v", ref, err)
			}
			if n := patches(mock); n != 0 {
				t.Errorf("sent %d PATCH requests, want none", n)
			}
		})
	}
}

func TestRenameForbiddenNamesThePermission(t *testing.T) {
	mock, _ := setupRename(t)
	mock.RegisterHandler("PATCH", unitsPath+"/0193c0de-0000-7000-8000-000000000004", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{"msg": "You don't have access to rename this business unit."}})
	})

	_, _, err := runBusinessUnit(t, "rename", "MAR", "Marine and Energy")
	if got := qerrors.GetExitCode(err); got != qerrors.ExitUnauthorized {
		t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitUnauthorized, err)
	}
	if !strings.Contains(err.Error(), "This operation needs business_unit:edit, held by admin, ops;") {
		t.Errorf("error lacks the permission note: %v", err)
	}
}

func TestRenameRefusesBadInputBeforeSending(t *testing.T) {
	for name, args := range map[string][]string{
		"blank name":    {"rename", "MAR", "  "},
		"long name":     {"rename", "MAR", strings.Repeat("n", 256)},
		"one argument":  {"rename", "MAR"},
		"bare group":    {},
		"unknown -o":    {"rename", "MAR", "Marine", "-o", "wide"},
		"three operand": {"rename", "MAR", "Marine", "Energy"},
	} {
		t.Run(name, func(t *testing.T) {
			mock, _ := setupRename(t)
			_, _, err := runBusinessUnit(t, args...)
			if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
				t.Errorf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
			}
			if requests := mock.Requests(); len(requests) != 0 {
				t.Errorf("sent %v", requests)
			}
		})
	}
}
