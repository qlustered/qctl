package get

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const businessUnitsPath = "/api/orgs/" + testOrgID + "/business-units"

func sampleBusinessUnit(n int, code, name string) business_units.Unit {
	return business_units.Unit{
		ID:             uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n)),
		Code:           code,
		Name:           name,
		OrganizationID: uuid.MustParse(testOrgID),
		CreatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		UpdatedAt:      time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
	}
}

func threeBusinessUnits() []business_units.Unit {
	return []business_units.Unit{
		sampleBusinessUnit(1, "AVI", "Aviation"),
		sampleBusinessUnit(2, "CAS", "Casualty"),
		sampleBusinessUnit(3, "MAR", "Marine"),
	}
}

// serveBusinessUnits answers the list from units, at most pageCap rows a
// page whatever limit is asked for, and records each request's query.
func serveBusinessUnits(mock *testutil.MockAPIServer, units []business_units.Unit, pageCap int) *[]string {
	var queries []string
	mock.RegisterHandler("GET", businessUnitsPath, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		page = max(page, 1)
		if limit < 1 {
			limit = 50
		}
		limit = min(limit, pageCap)
		start := min((page-1)*limit, len(units))
		end := min(start+limit, len(units))
		total := len(units)
		testutil.RespondJSON(w, http.StatusOK, business_units.Page{Results: append([]business_units.Unit{}, units[start:end]...), Page: &page, TotalRows: &total})
	})
	return &queries
}

func newBusinessUnitsTestEnv(t *testing.T) *testutil.MockAPIServer {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")
	return mock
}

func execGetBusinessUnits(t *testing.T, args ...string) (string, error) {
	t.Helper()
	rootCmd := newTestRootCmd()
	rootCmd.SilenceUsage = true
	rootCmd.SilenceErrors = true
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewBusinessUnitsCommand())
	rootCmd.AddCommand(getCmd)
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	rootCmd.SetArgs(append([]string{"get", "business-units"}, args...))
	err := rootCmd.Execute()
	return out.String(), err
}

func TestGetBusinessUnitsListsOnePage(t *testing.T) {
	mock := newBusinessUnitsTestEnv(t)
	queries := serveBusinessUnits(mock, threeBusinessUnits(), 1000)

	out, err := execGetBusinessUnits(t)
	if err != nil {
		t.Fatalf("get business-units: %v", err)
	}
	for _, want := range []string{"CODE", "NAME", "ID", "AVI", "Aviation", "MAR", "Marine", "0193c0de-0000-7000-8000-000000000003"} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
	if got := strings.Join(*queries, " "); got != "page=1&limit=50" {
		t.Errorf("queries = %s", got)
	}

	if _, err := execGetBusinessUnits(t, "--page", "2", "--limit", "2"); err != nil {
		t.Fatalf("get business-units --page 2: %v", err)
	}
	if got := (*queries)[1]; got != "page=2&limit=2" {
		t.Errorf("query = %s", got)
	}
}

func TestGetBusinessUnitsListAsJSONIsAListOfManifests(t *testing.T) {
	mock := newBusinessUnitsTestEnv(t)
	serveBusinessUnits(mock, threeBusinessUnits(), 1000)

	out, err := execGetBusinessUnits(t, "-o", "json")
	if err != nil {
		t.Fatalf("get business-units -o json: %v", err)
	}
	var list struct {
		Kind  string                    `json:"kind"`
		Items []business_units.Manifest `json:"items"`
		Total *int                      `json:"total"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if list.Kind != "List" || len(list.Items) != 3 || list.Total == nil || *list.Total != 3 {
		t.Fatalf("list = %+v", list)
	}
	item := list.Items[2]
	if item.Kind != "BusinessUnit" || item.APIVersion != "qluster.ai/v1" || item.Metadata.Code != "MAR" || item.Spec.Name != "Marine" || item.Status == nil {
		t.Errorf("item = %+v", item)
	}
}

func TestGetBusinessUnitsNamePrintsIDs(t *testing.T) {
	mock := newBusinessUnitsTestEnv(t)
	serveBusinessUnits(mock, threeBusinessUnits(), 1000)

	out, err := execGetBusinessUnits(t, "MAR", "AVI", "-o", "name")
	if err != nil {
		t.Fatalf("get business-units -o name: %v", err)
	}
	want := "business-unit/0193c0de-0000-7000-8000-000000000003\nbusiness-unit/0193c0de-0000-7000-8000-000000000001\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

// The unit named is on the server's second page: the lookup reads on while
// the total says rows remain.
func TestGetBusinessUnitsFindsACodeOnPage2(t *testing.T) {
	mock := newBusinessUnitsTestEnv(t)
	queries := serveBusinessUnits(mock, threeBusinessUnits(), 2)

	out, err := execGetBusinessUnits(t, "MAR", "-o", "yaml")
	if err != nil {
		t.Fatalf("get business-units MAR: %v", err)
	}
	var m business_units.Manifest
	if err := yaml.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if m.Kind != "BusinessUnit" || m.Metadata.Code != "MAR" || m.Spec.Name != "Marine" {
		t.Errorf("manifest = %+v", m)
	}
	if len(*queries) != 2 {
		t.Errorf("queries = %v, want two pages", *queries)
	}
}

func TestGetBusinessUnitsByID(t *testing.T) {
	mock := newBusinessUnitsTestEnv(t)
	serveBusinessUnits(mock, threeBusinessUnits(), 1000)

	out, err := execGetBusinessUnits(t, "0193c0de-0000-7000-8000-000000000002")
	if err != nil {
		t.Fatalf("get business-units <id>: %v", err)
	}
	if !strings.Contains(out, "CAS") || strings.Contains(out, "MAR") {
		t.Errorf("table = %s", out)
	}
}

func TestGetBusinessUnitsUnknownRefExits3(t *testing.T) {
	for _, ref := range []string{"NOPE", "0193c0de-0000-7000-8000-999999999999", "not a uuid"} {
		t.Run(ref, func(t *testing.T) {
			mock := newBusinessUnitsTestEnv(t)
			serveBusinessUnits(mock, threeBusinessUnits(), 1000)

			out, err := execGetBusinessUnits(t, "MAR", ref)
			if got := qerrors.GetExitCode(err); got != qerrors.ExitNotFound {
				t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitNotFound, err)
			}
			if !strings.Contains(err.Error(), ref) || strings.Contains(err.Error(), `"MAR"`) {
				t.Errorf("error should name %q alone: %v", ref, err)
			}
			if out != "" {
				t.Errorf("printed before failing: %s", out)
			}
		})
	}
}

func TestGetBusinessUnitsRefusesPaginationBesideNames(t *testing.T) {
	newBusinessUnitsTestEnv(t)
	_, err := execGetBusinessUnits(t, "MAR", "--limit", "5")
	if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
	}
}

// An external user may hold source:list and still be refused the list, so
// the 403 must not blame a missing permission.
func TestGetBusinessUnitsExternal403HasNoPermissionNote(t *testing.T) {
	mock := newBusinessUnitsTestEnv(t)
	mock.RegisterHandler("GET", businessUnitsPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{"msg": "Only users inside your organization can do this."}})
	})

	_, err := execGetBusinessUnits(t)
	if got := qerrors.GetExitCode(err); got != qerrors.ExitUnauthorized {
		t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitUnauthorized, err)
	}
	if !strings.Contains(err.Error(), "Only users inside your organization can do this.") {
		t.Errorf("server message lost: %v", err)
	}
	if strings.Contains(err.Error(), "This operation needs") || strings.Contains(err.Error(), "source:list") {
		t.Errorf("list 403 carries a permission note: %v", err)
	}
}
