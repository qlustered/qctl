package describe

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
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cloud_sources"
	"github.com/qlustered/qctl/internal/config"
	"github.com/qlustered/qctl/internal/testutil"
)

// describeUnitID is the id of the nth business unit listUnits serves.
func describeUnitID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n))
}

// listUnits serves AVI, CAS, ENG, MAR and PRO, units 1 to 5, two a page
// whatever limit is asked for, with the total, counting each request.
func listUnits(calls *int) http.HandlerFunc {
	codes := []string{"AVI", "CAS", "ENG", "MAR", "PRO"}
	units := make([]api.BusinessUnitSchemaFull, len(codes))
	for i, code := range codes {
		units[i] = api.BusinessUnitSchemaFull{
			ID: describeUnitID(i + 1), Code: code, Name: "Unit " + code,
			CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		*calls++
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		start := min((page-1)*2, len(units))
		end := min(start+2, len(units))
		testutil.RespondJSON(w, http.StatusOK, api.BusinessUnitsListSchema{
			Results: units[start:end], Page: &page, TotalRows: testutil.IntPtr(len(units)),
		})
	}
}

// describeInUnit runs `qctl describe cloud-source 42 args...` against the
// sample source in business unit unit, or in none when unit is nil, with
// units answering the business unit list. It returns stdout and stderr.
func describeInUnit(t *testing.T, unit *uuid.UUID, units http.HandlerFunc, args ...string) (string, string, error) {
	t.Helper()
	env := testutil.NewTestEnv(t)
	defer env.Cleanup()
	mock := testutil.NewMockAPIServer()
	defer mock.Close()

	full := sampleCloudSourceFullResponse()
	full.BusinessUnitID = unit
	org := "/api/orgs/" + testOrgID
	mock.RegisterHandler("GET", org+"/data-sources/42", cloudSourceJSON(full))
	mock.RegisterHandler("GET", org+"/data-sources/42/tiny", cloudSourceJSON(sampleCloudSourceTinyResponse()))
	mock.RegisterHandler("GET", org+"/datasets/11/quarantine/count-by-status", cloudSourceJSON(map[string]int{}))
	mock.RegisterHandler("GET", org+"/business-units", units)
	env.SetupConfigWithOrg(mock.URL(), "test@example.com", testOrgID)
	endpointKey, _ := config.NormalizeEndpointKey(mock.URL())
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	rootCmd := setupDescribeCloudSourceRoot()
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(append([]string{"describe", "cloud-source", "42"}, args...))
	err := rootCmd.Execute()
	return stdout.String(), stderr.String(), err
}

// The source's unit is CODE (NAME), found on whichever page of the list holds
// it, and the structured summary carries its id, code and name.
func TestDescribeCloudSource_BusinessUnit(t *testing.T) {
	pro := describeUnitID(5)
	var calls int
	out, stderr, err := describeInUnit(t, &pro, listUnits(&calls))
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if !strings.Contains(out, "Business unit: PRO (Unit PRO)\n") || stderr != "" {
		t.Errorf("stdout lacks the unit, or stderr = %q:\n%s", stderr, out)
	}
	if calls != 3 {
		t.Errorf("listed %d pages, want 3: PRO is on the third", calls)
	}

	out, _, err = describeInUnit(t, &pro, listUnits(new(int)), "-o", "json")
	if err != nil {
		t.Fatalf("describe -o json: %v", err)
	}
	var s cloud_sources.Summary
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("not a summary: %v\n%s", err, out)
	}
	if want := (cloud_sources.BusinessUnit{ID: pro, Code: "PRO", Name: "Unit PRO"}); s.BusinessUnit == nil || *s.BusinessUnit != want {
		t.Errorf("business_unit = %+v, want %+v", s.BusinessUnit, want)
	}
}

// A refused list, an external user's 403 among them, does not fail the
// describe: the summary shows the unit's id and stderr says why. A unit the
// list does not hold shows its id too.
func TestDescribeCloudSource_BusinessUnitFallsBackToItsID(t *testing.T) {
	pro := describeUnitID(5)
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			out, stderr, err := describeInUnit(t, &pro, respondStatus(status))
			if err != nil {
				t.Fatalf("a refused unit list failed the describe: %v", err)
			}
			if !strings.Contains(out, "Business unit: "+pro.String()+"\n") {
				t.Errorf("stdout lacks the unit's id:\n%s", out)
			}
			if !strings.Contains(stderr, "warning: business unit code and name unavailable:") {
				t.Errorf("stderr = %q, want the warning", stderr)
			}
		})
	}

	t.Run("not listed", func(t *testing.T) {
		missing := describeUnitID(9)
		out, stderr, err := describeInUnit(t, &missing, listUnits(new(int)))
		if err != nil {
			t.Fatalf("describe: %v", err)
		}
		if !strings.Contains(out, "Business unit: "+missing.String()+"\n") || stderr != "" {
			t.Errorf("stderr = %q, stdout lacks the unit's id:\n%s", stderr, out)
		}
	})
}

// A source in no unit shows (none), is null in the structured summary, and
// costs no list request.
func TestDescribeCloudSource_NoBusinessUnit(t *testing.T) {
	var calls int
	out, _, err := describeInUnit(t, nil, listUnits(&calls))
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if !strings.Contains(out, "Business unit: (none)\n") {
		t.Errorf("stdout lacks the (none) unit:\n%s", out)
	}
	out, _, err = describeInUnit(t, nil, listUnits(&calls), "-o", "json")
	if err != nil {
		t.Fatalf("describe -o json: %v", err)
	}
	var members map[string]any
	if err := json.Unmarshal([]byte(out), &members); err != nil {
		t.Fatalf("not an object: %v\n%s", err, out)
	}
	if unit, ok := members["business_unit"]; !ok || unit != nil {
		t.Errorf("business_unit = %v (present: %t), want null", unit, ok)
	}
	if calls != 0 {
		t.Errorf("a source in no unit listed business units %d times", calls)
	}
}
