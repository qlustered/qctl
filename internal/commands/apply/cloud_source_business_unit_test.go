package apply

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cloud_sources"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"gopkg.in/yaml.v3"
)

// testBusinessUnitID is the id of the nth business unit serveBusinessUnits
// lists.
func testBusinessUnitID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n))
}

// testBusinessUnitCodes are the codes serveBusinessUnits lists, in order: unit
// n is testBusinessUnitCodes[n-1].
var testBusinessUnitCodes = []string{"AVI", "CAS", "ENG", "MAR", "PRO"}

// serveBusinessUnits lists testBusinessUnitCodes as the organization's
// business units, two a page whatever limit is asked for, with the total, and
// returns each list request's page.
func serveBusinessUnits(t *testing.T, s *cloudSourceServer) *[]int {
	t.Helper()
	var pages []int
	units := make([]api.BusinessUnitSchemaFull, len(testBusinessUnitCodes))
	for i, code := range testBusinessUnitCodes {
		units[i] = api.BusinessUnitSchemaFull{
			ID: testBusinessUnitID(i + 1), Code: code, Name: "Unit " + code,
			CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		}
	}
	s.mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/business-units", func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		pages = append(pages, page)
		start := min((page-1)*2, len(units))
		end := min(start+2, len(units))
		testutil.RespondJSON(w, http.StatusOK, api.BusinessUnitsListSchema{
			Results: units[start:end], Page: &page, TotalRows: testutil.IntPtr(len(units)),
		})
	})
	return &pages
}

// unitListed reports whether s received a business unit list request.
func (s *cloudSourceServer) unitListed() bool {
	for _, r := range s.mock.Requests() {
		if strings.HasPrefix(r, "GET /api/orgs/"+testOrgID+"/business-units") {
			return true
		}
	}
	return false
}

// withBusinessUnit is sampleCloudSourceFull in business unit 4.
func withBusinessUnit() *cloud_sources.CloudSourceFull {
	existing := sampleCloudSourceFull()
	id := testBusinessUnitID(4)
	existing.BusinessUnitID = &id
	return existing
}

// A code resolves to its unit's id, read through every page it takes, before
// the plan: the update sends business_unit_id, and a create posts it.
func TestApplyCloudSourceResolvesTheBusinessUnitCode(t *testing.T) {
	pro := testBusinessUnitID(5)
	t.Run("update", func(t *testing.T) {
		server := newCloudSourceServer(t, sampleCloudSourceFull())
		pages := serveBusinessUnits(t, server)
		if _, err := server.apply(t, s3OrdersManifest("  business_unit: PRO\n"), "--yes"); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if !reflect.DeepEqual(*pages, []int{1, 2, 3}) {
			t.Errorf("listed pages %v, want [1 2 3]: PRO is on the third", *pages)
		}
		if len(server.bodies) != 1 {
			t.Fatalf("got %d writes, want one PATCH", len(server.bodies))
		}
		if got, want := string(server.bodies[0]["business_unit_id"]), `"`+pro.String()+`"`; got != want {
			t.Errorf("PATCH business_unit_id = %s, want %s", got, want)
		}
		if _, ok := server.bodies[0]["business_unit"]; ok {
			t.Errorf("PATCH carries the code: %v", server.bodies[0])
		}
	})
	t.Run("create", func(t *testing.T) {
		server := newCloudSourceServer(t, nil)
		serveBusinessUnits(t, server)
		manifest := s3OrdersManifest("  business_unit: MAR\n  s3_access_key: AKIA\n  s3_secret_key: secret\n")
		if _, err := server.apply(t, manifest); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if len(server.bodies) != 1 {
			t.Fatalf("got %d writes, want one POST", len(server.bodies))
		}
		if got, want := string(server.bodies[0]["business_unit_id"]), `"`+testBusinessUnitID(4).String()+`"`; got != want {
			t.Errorf("POST business_unit_id = %s, want %s", got, want)
		}
		if _, ok := server.bodies[0]["business_unit"]; ok {
			t.Errorf("POST carries the code: %v", server.bodies[0])
		}
	})
}

// A manifest that names neither key clears the source's unit, and reads no
// business unit.
func TestApplyCloudSourceOmittedBusinessUnitClears(t *testing.T) {
	server := newCloudSourceServer(t, withBusinessUnit())
	serveBusinessUnits(t, server)
	if _, err := server.apply(t, s3OrdersManifest(""), "--yes"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(server.bodies) != 1 {
		t.Fatalf("got %d writes, want one PATCH", len(server.bodies))
	}
	if got, ok := server.bodies[0]["business_unit_id"]; !ok || string(got) != "null" {
		t.Errorf("PATCH business_unit_id = %s (present: %t), want null", got, ok)
	}
	if server.unitListed() {
		t.Error("a manifest without spec.business_unit listed business units")
	}
}

// The code and the id together must name one unit: then they match the live
// unit and send nothing; otherwise the manifest is refused before any write.
func TestApplyCloudSourceBusinessUnitCodeAndID(t *testing.T) {
	both := func(code string, id uuid.UUID) string {
		return s3OrdersManifest("  business_unit: " + code + "\n  business_unit_id: " + id.String() + "\n")
	}
	t.Run("the same unit", func(t *testing.T) {
		server := newCloudSourceServer(t, withBusinessUnit())
		serveBusinessUnits(t, server)
		forbidCloudSourcePrompt(t)
		stdout, err := server.apply(t, both("MAR", testBusinessUnitID(4)))
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if stdout != "cloud-source/s3-orders unchanged\n" || len(server.writes()) > 0 {
			t.Errorf("stdout = %q, writes = %v, want unchanged and none", stdout, server.writes())
		}
	})
	t.Run("different units", func(t *testing.T) {
		server := newCloudSourceServer(t, withBusinessUnit())
		serveBusinessUnits(t, server)
		_, err := server.apply(t, both("MAR", testBusinessUnitID(5)), "--yes")
		if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
			t.Fatalf("exit code = %d, want 2: %v", code, err)
		}
		if !strings.Contains(err.Error(), "spec.business_unit") || !strings.Contains(err.Error(), "spec.business_unit_id") {
			t.Errorf("the error names neither key: %v", err)
		}
		if writes := server.writes(); len(writes) > 0 {
			t.Errorf("a conflicting manifest sent %v", writes)
		}
	})
}

// A blank code and an id that is not a UUID exit 2 before any request; a code
// no unit of the organization has exits 3 before any write.
func TestApplyCloudSourceBusinessUnitRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		want        int
		noRequest   bool
	}{
		{"empty code", "  business_unit: \"\"\n", qerrors.ExitBadUsage, true},
		{"blank code", "  business_unit: \"  \"\n", qerrors.ExitBadUsage, true},
		{"malformed id", "  business_unit_id: not-a-uuid\n", qerrors.ExitBadUsage, true},
		{"unknown code", "  business_unit: NOPE\n", qerrors.ExitNotFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newCloudSourceServer(t, sampleCloudSourceFull())
			serveBusinessUnits(t, server)
			_, err := server.apply(t, s3OrdersManifest(tc.extra), "--yes")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Fatalf("exit code = %d, want %d: %v", code, tc.want, err)
			}
			if tc.noRequest && len(server.mock.Requests()) > 0 {
				t.Errorf("a refused manifest sent %v", server.mock.Requests())
			}
			if writes := server.writes(); len(writes) > 0 {
				t.Errorf("a refused manifest sent %v", writes)
			}
		})
	}
}

// A business_unit_id of no unit of the organization, another organization's
// included, is the server's 404 at body.business_unit_id: exit 3.
func TestApplyCloudSourceAnotherOrganizationsBusinessUnitIsNotFound(t *testing.T) {
	server := newCloudSourceServer(t, sampleCloudSourceFull())
	other := uuid.MustParse("7f1e2d3c-4b5a-4c6d-8e7f-0a1b2c3d4e5f")
	server.mock.RegisterHandler("PATCH", "/api/orgs/"+testOrgID+"/data-sources/42", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusNotFound, map[string]any{
			"detail": map[string]any{"msg": "Business unit " + other.String() + " not found.", "loc": []string{"body", "business_unit_id"}},
		})
	})
	_, err := server.apply(t, s3OrdersManifest("  business_unit_id: "+other.String()+"\n"), "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitNotFound {
		t.Fatalf("exit code = %d, want 3: %v", code, err)
	}
}

// An external user's PATCH may not carry business_unit_id at all, null
// included. PATCH carries changed keys only, so the user's apply is refused
// only when it changes the source's unit.
func TestApplyCloudSourceExternalUserIsRefusedOnlyAUnitChange(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		refused     bool
	}{
		{"unit unchanged", "  business_unit_id: " + testBusinessUnitID(4).String() + "\n  schedule: \"@daily\"\n", false},
		{"unit left out", "  schedule: \"@daily\"\n", true},
		{"another unit", "  business_unit_id: " + testBusinessUnitID(5).String() + "\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newCloudSourceServer(t, withBusinessUnit())
			var sent []map[string]json.RawMessage
			server.mock.RegisterHandler("PATCH", "/api/orgs/"+testOrgID+"/data-sources/42", func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode PATCH body: %v", err)
				}
				sent = append(sent, body)
				if _, ok := body["business_unit_id"]; ok {
					testutil.RespondJSON(w, http.StatusForbidden, map[string]any{
						"detail": "An external user can only change parsing settings and the schedule of a cloud source.",
					})
					return
				}
				testutil.RespondJSON(w, http.StatusOK, withBusinessUnit())
			})
			_, err := server.apply(t, s3OrdersManifest(tc.extra), "--yes")
			if len(sent) != 1 {
				t.Fatalf("got %d PATCHes, want 1", len(sent))
			}
			_, carried := sent[0]["business_unit_id"]
			if carried != tc.refused {
				t.Errorf("PATCH carries business_unit_id: %t, want %t (%v)", carried, tc.refused, sent[0])
			}
			if tc.refused {
				if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
					t.Errorf("exit code = %d, want 4: %v", code, err)
				}
				return
			}
			if err != nil {
				t.Errorf("an apply that keeps the unit failed: %v", err)
			}
		})
	}
}

// get cloud-source -o yaml exports business_unit_id, never the code, and the
// unedited export of a source in a unit re-applies with no change and no
// business unit read.
func TestApplyCloudSourceExportInABusinessUnitReappliesUnchanged(t *testing.T) {
	existing := withBusinessUnit()
	exported, err := cloud_sources.APIResponseToManifest(existing)
	if err != nil {
		t.Fatalf("export the cloud source: %v", err)
	}
	exportedYAML, err := yaml.Marshal(exported)
	if err != nil {
		t.Fatalf("marshal the exported manifest: %v", err)
	}
	if !strings.Contains(string(exportedYAML), "business_unit_id: "+testBusinessUnitID(4).String()) ||
		strings.Contains(string(exportedYAML), "business_unit:") {
		t.Fatalf("the export does not carry business_unit_id alone:\n%s", exportedYAML)
	}

	server := newCloudSourceServer(t, existing)
	serveBusinessUnits(t, server)
	forbidCloudSourcePrompt(t)
	stdout, err := server.apply(t, string(exportedYAML))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stdout != "cloud-source/s3-orders unchanged\n" || len(server.writes()) > 0 {
		t.Errorf("stdout = %q, writes = %v, want unchanged and none", stdout, server.writes())
	}
	if server.unitListed() {
		t.Error("re-applying an export listed business units")
	}
}

// An external user is refused the business unit list, so a manifest naming
// the unit by code exits 4 for one, before any write.
func TestApplyCloudSourceRefusedUnitListExits4(t *testing.T) {
	server := newCloudSourceServer(t, withBusinessUnit())
	server.mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/business-units", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": "Only users inside your organization can do this."})
	})
	_, err := server.apply(t, s3OrdersManifest("  business_unit: MAR\n"), "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
		t.Fatalf("exit code = %d, want 4: %v", code, err)
	}
	if writes := server.writes(); len(writes) > 0 {
		t.Errorf("a refused unit list still sent %v", writes)
	}
}
