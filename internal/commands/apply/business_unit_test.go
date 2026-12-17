package apply

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/commands/get"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
)

const businessUnitsPath = "/api/orgs/" + testOrgID + "/business-units"

func businessUnitFixture(n int, code, name string) business_units.Unit {
	return business_units.Unit{
		ID:             uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n)),
		Code:           code,
		Name:           name,
		OrganizationID: uuid.MustParse(testOrgID),
		CreatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		UpdatedAt:      time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
	}
}

// businessUnitServer is a fake of atlas's three business unit routes: the
// list pages its units by code, at most pageCap rows a page, a create adds a
// unit and a rename changes one's name.
type businessUnitServer struct {
	units   []business_units.Unit
	pageCap int
	writes  []string
}

func setupBusinessUnitApply(t *testing.T, pageCap int, units ...business_units.Unit) (*testutil.TestEnv, *testutil.MockAPIServer, *businessUnitServer) {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	s := &businessUnitServer{units: units, pageCap: pageCap}
	mock.RegisterHandler("GET", businessUnitsPath, func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		page = max(page, 1)
		limit = min(max(limit, 1), s.pageCap)
		start := min((page-1)*limit, len(s.units))
		end := min(start+limit, len(s.units))
		total := len(s.units)
		testutil.RespondJSON(w, http.StatusOK, business_units.Page{Results: append([]business_units.Unit{}, s.units[start:end]...), Page: &page, TotalRows: &total})
	})
	mock.RegisterHandler("POST", businessUnitsPath, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.writes = append(s.writes, "POST "+string(raw))
		var body struct{ Code, Name string }
		_ = json.Unmarshal(raw, &body)
		unit := businessUnitFixture(100+len(s.units), body.Code, body.Name)
		s.units = append(s.units, unit)
		testutil.RespondJSON(w, http.StatusCreated, unit)
	})
	for i := range units {
		mock.RegisterHandler("PATCH", businessUnitsPath+"/"+units[i].ID.String(), func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			s.writes = append(s.writes, "PATCH "+s.units[i].Code+" "+string(raw))
			var body struct{ Name string }
			_ = json.Unmarshal(raw, &body)
			s.units[i].Name = body.Name
			testutil.RespondJSON(w, http.StatusOK, s.units[i])
		})
	}
	return env, mock, s
}

const marineDoc = "apiVersion: qluster.ai/v1\nkind: BusinessUnit\nmetadata:\n  code: MAR\nspec:\n  name: %s\n"

func TestApplyBusinessUnitCreatesAnAbsentUnit(t *testing.T) {
	env, _, s := setupBusinessUnitApply(t, 1000, businessUnitFixture(1, "AVI", "Aviation"))

	stdout, _, err := execApplyStreams(t, env.CreateFile("bu.yaml", fmt.Sprintf(marineDoc, "Marine")), "--yes")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !strings.Contains(stdout, "business-unit/MAR created") {
		t.Errorf("stdout = %q", stdout)
	}
	if strings.Join(s.writes, "\n") != `POST {"code":"MAR","name":"Marine"}` {
		t.Errorf("writes = %v", s.writes)
	}
}

func TestApplyBusinessUnitRenamesOnAnotherName(t *testing.T) {
	env, _, s := setupBusinessUnitApply(t, 1000, businessUnitFixture(4, "MAR", "Marine"))

	stdout, _, err := execApplyStreams(t, env.CreateFile("bu.yaml", fmt.Sprintf(marineDoc, "Marine and Energy")), "--yes")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !strings.Contains(stdout, "business-unit/MAR renamed") {
		t.Errorf("stdout = %q", stdout)
	}
	if strings.Join(s.writes, "\n") != `PATCH MAR {"name":"Marine and Energy"}` {
		t.Errorf("writes = %v", s.writes)
	}
}

func TestApplyBusinessUnitUnchangedSendsNothing(t *testing.T) {
	env, _, s := setupBusinessUnitApply(t, 1000, businessUnitFixture(4, "MAR", "Marine"))

	stdout, _, err := execApplyStreams(t, env.CreateFile("bu.yaml", fmt.Sprintf(marineDoc, "' Marine '")), "-o", "name")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stdout != "business-unit/0193c0de-0000-7000-8000-000000000004\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if len(s.writes) != 0 {
		t.Errorf("writes = %v", s.writes)
	}
}

// The unit is on the server's second page: apply finds it there and renames
// it instead of creating a second unit with its code.
func TestApplyBusinessUnitFindsTheCodeOnPage2(t *testing.T) {
	env, mock, s := setupBusinessUnitApply(t, 2,
		businessUnitFixture(1, "AVI", "Aviation"),
		businessUnitFixture(2, "CAS", "Casualty"),
		businessUnitFixture(4, "MAR", "Marine"))

	if _, _, err := execApplyStreams(t, env.CreateFile("bu.yaml", fmt.Sprintf(marineDoc, "Marine and Energy")), "--yes"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if strings.Join(s.writes, "\n") != `PATCH MAR {"name":"Marine and Energy"}` {
		t.Errorf("writes = %v", s.writes)
	}
	gets := 0
	for _, request := range mock.Requests() {
		if request == "GET "+businessUnitsPath {
			gets++
		}
	}
	if gets != 2 {
		t.Errorf("list reads = %d, want 2", gets)
	}
}

func TestApplyBusinessUnitsInFileOrder(t *testing.T) {
	env, _, s := setupBusinessUnitApply(t, 1000, businessUnitFixture(4, "MAR", "Marine"))
	docs := "apiVersion: qluster.ai/v1\nkind: BusinessUnit\nmetadata: {code: ZED}\nspec: {name: Zed}\n---\n" +
		fmt.Sprintf(marineDoc, "Marine and Energy") +
		"---\napiVersion: qluster.ai/v1\nkind: BusinessUnit\nmetadata: {code: AVI}\nspec: {name: Aviation}\n"

	stdout, _, err := execApplyStreams(t, env.CreateFile("bu.yaml", docs), "--yes")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	want := []string{
		`POST {"code":"ZED","name":"Zed"}`,
		`PATCH MAR {"name":"Marine and Energy"}`,
		`POST {"code":"AVI","name":"Aviation"}`,
	}
	if strings.Join(s.writes, "\n") != strings.Join(want, "\n") {
		t.Errorf("writes = %v, want %v", s.writes, want)
	}
	zed, mar, avi := strings.Index(stdout, "business-unit/ZED created"), strings.Index(stdout, "business-unit/MAR renamed"), strings.Index(stdout, "business-unit/AVI created")
	if zed < 0 || mar < zed || avi < mar {
		t.Errorf("stdout out of file order:\n%s", stdout)
	}
}

// What `get business-units <code> -o yaml` prints applies back unchanged,
// status block and all.
func TestApplyBusinessUnitExportReappliesUnchanged(t *testing.T) {
	env, _, s := setupBusinessUnitApply(t, 1000, businessUnitFixture(1, "AVI", "Aviation"), businessUnitFixture(4, "MAR", "Marine"))

	rootCmd := setupApplyRoot()
	rootCmd.SilenceUsage = true
	rootCmd.SilenceErrors = true
	rootCmd.PersistentFlags().Bool("no-headers", false, "")
	rootCmd.PersistentFlags().Int("max-column-width", 80, "")
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(get.NewBusinessUnitsCommand())
	rootCmd.AddCommand(getCmd)
	var exported bytes.Buffer
	rootCmd.SetOut(&exported)
	rootCmd.SetErr(io.Discard)
	rootCmd.SetArgs([]string{"get", "business-units", "MAR", "-o", "yaml"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("get: %v", err)
	}
	if !strings.Contains(exported.String(), "status:") {
		t.Fatalf("export has no status block:\n%s", exported.String())
	}

	stdout, stderr, err := execApplyStreams(t, env.CreateFile("marine.yaml", exported.String()))
	if err != nil {
		t.Fatalf("apply the export: %v\n%s", err, exported.String())
	}
	if !strings.Contains(stdout+stderr, "business-unit/MAR unchanged") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
	if len(s.writes) != 0 {
		t.Errorf("writes = %v", s.writes)
	}
}

func TestApplyBusinessUnitStrictManifestExits2(t *testing.T) {
	cases := map[string]string{
		"unknown spec key":       "metadata: {code: MAR}\nspec: {name: Marine, owner: ops}\n",
		"no code":                "metadata: {}\nspec: {name: Marine}\n",
		"metadata.name, no code": "metadata: {name: MAR}\nspec: {name: Marine}\n",
		"another kind's key":     "metadata: {code: MAR, instance_name: marine}\nspec: {name: Marine}\n",
		"blank name":             "metadata: {code: MAR}\nspec: {name: ' '}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			env, mock, _ := setupBusinessUnitApply(t, 1000)
			_, _, err := execApplyStreams(t, env.CreateFile("bu.yaml", "apiVersion: qluster.ai/v1\nkind: BusinessUnit\n"+body), "--yes")
			if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
				t.Errorf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
			}
			if requests := mock.Requests(); len(requests) != 0 {
				t.Errorf("sent %v", requests)
			}
		})
	}
}
