package create

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const (
	businessUnitsPath = "/api/orgs/" + testOrgID + "/business-units"
	marineUnitID      = "0193c0de-0000-7000-8000-000000000004"
)

func setupBusinessUnitCreate(t *testing.T) (*testutil.MockAPIServer, *[]map[string]string) {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	var bodies []map[string]string
	mock.RegisterHandler("POST", businessUnitsPath, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]string
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		testutil.RespondJSON(w, http.StatusCreated, business_units.Unit{
			ID:             uuid.MustParse(marineUnitID),
			Code:           body["code"],
			Name:           body["name"],
			OrganizationID: uuid.MustParse(testOrgID),
			CreatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
			UpdatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		})
	})
	return mock, &bodies
}

func TestCreateBusinessUnit(t *testing.T) {
	_, bodies := setupBusinessUnitCreate(t)

	stdout, _, err := execCreate(t, "create", "business-unit", " MAR ", "--name", "Marine ", "-o", "table")
	if err != nil {
		t.Fatalf("create business-unit: %v", err)
	}
	if stdout != "business-unit/MAR created\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if len(*bodies) != 1 || (*bodies)[0]["code"] != "MAR" || (*bodies)[0]["name"] != "Marine" {
		t.Errorf("request bodies = %v, want one with code MAR and name Marine", *bodies)
	}
}

func TestCreateBusinessUnitOutputFormats(t *testing.T) {
	setupBusinessUnitCreate(t)

	stdout, stderr, err := execCreate(t, "create", "business-unit", "MAR", "--name", "Marine", "-o", "name")
	if err != nil || stdout != "business-unit/"+marineUnitID+"\n" || !strings.Contains(stderr, "business-unit/MAR created") {
		t.Fatalf("-o name: stdout = %q, stderr = %q, err = %v", stdout, stderr, err)
	}

	stdout, _, err = execCreate(t, "create", "business-unit", "MAR", "--name", "Marine", "-o", "json")
	if err != nil {
		t.Fatalf("-o json: %v", err)
	}
	var m business_units.Manifest
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout)
	}
	if m.Kind != business_units.Kind || m.Metadata.Code != "MAR" || m.Spec.Name != "Marine" || m.Status == nil || m.Status.ID.String() != marineUnitID {
		t.Errorf("manifest = %+v", m)
	}
}

func TestCreateBusinessUnitCodeTakenExits2WithAHint(t *testing.T) {
	mock, _ := setupBusinessUnitCreate(t)
	mock.RegisterHandler("POST", businessUnitsPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusConflict, map[string]any{"detail": map[string]any{
			"msg":        "A business unit with this code already exists in this organization.",
			"error_code": "ERR_DB_UNIQUE_VIOLATION",
		}})
	})

	_, _, err := execCreate(t, "create", "business-unit", "MAR", "--name", "Marine", "-o", "table")
	if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
	}
	for _, want := range []string{"already exists", "qctl business-unit rename MAR", "qctl apply -f"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}

// An agent holds no business_unit:create; the refusal names who does.
func TestCreateBusinessUnitForbiddenNamesThePermission(t *testing.T) {
	mock, _ := setupBusinessUnitCreate(t)
	mock.RegisterHandler("POST", businessUnitsPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{
			"msg": "You don't have access to create business units.",
		}})
	})

	_, _, err := execCreate(t, "create", "business-unit", "MAR", "--name", "Marine", "-o", "table")
	if got := qerrors.GetExitCode(err); got != qerrors.ExitUnauthorized {
		t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitUnauthorized, err)
	}
	if !strings.Contains(err.Error(), "This operation needs business_unit:create, held by admin, ops;") {
		t.Errorf("error lacks the permission note: %v", err)
	}
}

func TestCreateBusinessUnitRefusesBadInputBeforeSending(t *testing.T) {
	cases := map[string][]string{
		"blank code": {"create", "business-unit", "  ", "--name", "Marine"},
		"long code":  {"create", "business-unit", strings.Repeat("C", 65), "--name", "Marine"},
		"blank name": {"create", "business-unit", "MAR", "--name", " "},
		"long name":  {"create", "business-unit", "MAR", "--name", strings.Repeat("n", 256)},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			mock, bodies := setupBusinessUnitCreate(t)
			_, _, err := execCreate(t, args...)
			if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
				t.Errorf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
			}
			if len(*bodies) != 0 || len(mock.Requests()) != 0 {
				t.Errorf("sent %v", mock.Requests())
			}
		})
	}
}
