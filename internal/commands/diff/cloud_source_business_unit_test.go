package diff

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// diffUnitID is the id of the nth business unit serveDiffBusinessUnits lists.
func diffUnitID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n))
}

// serveDiffBusinessUnits lists AVI, CAS, ENG, MAR and PRO, units 1 to 5, two
// a page whatever limit is asked for, with the total.
func serveDiffBusinessUnits(mock *testutil.MockAPIServer) {
	codes := []string{"AVI", "CAS", "ENG", "MAR", "PRO"}
	units := make([]api.BusinessUnitSchemaFull, len(codes))
	for i, code := range codes {
		units[i] = api.BusinessUnitSchemaFull{
			ID: diffUnitID(i + 1), Code: code, Name: "Unit " + code,
			CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		}
	}
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/business-units", func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		start := min((page-1)*2, len(units))
		end := min(start+2, len(units))
		testutil.RespondJSON(w, http.StatusOK, api.BusinessUnitsListSchema{
			Results: units[start:end], Page: &page, TotalRows: testutil.IntPtr(len(units)),
		})
	})
}

// diff -f resolves spec.business_unit before comparing, and previews the
// clear of a unit the manifest leaves out, as apply sends them.
func TestDiffCloudSource_BusinessUnit(t *testing.T) {
	const matching = "  s3_bucket: raw-orders\n  csv_delimiter: \";\"\n"
	for _, tc := range []struct {
		name     string
		liveUnit int
		extra    string
		line     string
		wantBody string
	}{
		{"a code beyond page one is set", 0, "  business_unit: PRO\n",
			`SET      spec.business_unit_id: null → "` + diffUnitID(5).String() + `"`, `"` + diffUnitID(5).String() + `"`},
		{"a unit left out is cleared", 4, "",
			`CLEAR    spec.business_unit_id: "` + diffUnitID(4).String() + `" → null`, "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, mock := newDiffTestEnv(t)
			live := liveCloudSource()
			if tc.liveUnit > 0 {
				id := diffUnitID(tc.liveUnit)
				live.BusinessUnitID = &id
			}
			registerCloudSource(t, mock, live)
			serveDiffBusinessUnits(mock)

			stdout, _, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", matching+tc.extra)))
			if code := qerrors.GetExitCode(err); err == nil || code != 1 {
				t.Fatalf("differences must exit 1, got %v (code %d)", err, code)
			}
			if !strings.Contains(stdout, tc.line) {
				t.Errorf("stdout lacks %q:\n%s", tc.line, stdout)
			}
			body := csRequestBody(t, stdout, "PATCH /data-sources/42")
			if got := string(body["business_unit_id"]); got != tc.wantBody {
				t.Errorf("PATCH business_unit_id = %s, want %s", got, tc.wantBody)
			}
		})
	}

	t.Run("a code naming the live unit is no difference", func(t *testing.T) {
		env, mock := newDiffTestEnv(t)
		live := liveCloudSource()
		id := diffUnitID(4)
		live.BusinessUnitID = &id
		registerCloudSource(t, mock, live)
		serveDiffBusinessUnits(mock)
		stdout, _, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", matching+"  business_unit: MAR\n")))
		if err != nil || stdout != "" {
			t.Fatalf("no differences must exit 0 and print nothing, got %v:\n%s", err, stdout)
		}
	})
}

// diff -f refuses what apply refuses: a blank code or a code and an id naming
// different units exit 2, and a code no unit has exits 3, with no preview.
func TestDiffCloudSource_BusinessUnitRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		want        int
	}{
		{"empty code", "  business_unit: \"\"\n", qerrors.ExitBadUsage},
		{"code and id disagree", "  business_unit: MAR\n  business_unit_id: " + diffUnitID(5).String() + "\n", qerrors.ExitBadUsage},
		{"unknown code", "  business_unit: NOPE\n", qerrors.ExitNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, mock := newDiffTestEnv(t)
			registerCloudSource(t, mock, liveCloudSource())
			serveDiffBusinessUnits(mock)
			stdout, _, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", "  s3_bucket: raw-orders\n"+tc.extra)))
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Fatalf("exit code = %d, want %d: %v", code, tc.want, err)
			}
			if stdout != "" {
				t.Errorf("a refused manifest printed a preview:\n%s", stdout)
			}
		})
	}
}
