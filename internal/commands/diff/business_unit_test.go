package diff

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/business_units"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

func serveMarine(mock *testutil.MockAPIServer) {
	total := 1
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/business-units", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, business_units.Page{TotalRows: &total, Results: []business_units.Unit{{
			ID:             uuid.MustParse("0193c0de-0000-7000-8000-000000000004"),
			Code:           "MAR",
			Name:           "Marine",
			OrganizationID: uuid.MustParse(testOrgID),
			CreatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
			UpdatedAt:      time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
		}}})
	})
}

func TestDiffBusinessUnit(t *testing.T) {
	cases := []struct {
		name, code, unitName string
		wantExit             int
		wantOut              []string
	}{
		{"same name", "MAR", "' Marine '", 0, nil},
		{"another name", "MAR", "Marine and Energy", 1, []string{`name : "Marine" -> "Marine and Energy"`, `{"name":"Marine and Energy"}`}},
		{"absent", "AVI", "Aviation", 1, []string{`code : null -> "AVI"`, `name : null -> "Aviation"`, `{"code":"AVI","name":"Aviation"}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, mock := newDiffTestEnv(t)
			serveMarine(mock)
			path := env.CreateFile("bu.yaml", "apiVersion: qluster.ai/v1\nkind: BusinessUnit\nmetadata: {code: "+tc.code+"}\nspec: {name: "+tc.unitName+"}\n")

			stdout, _, err := execDiff(t, path)
			if got := qerrors.GetExitCode(err); got != tc.wantExit {
				t.Fatalf("exit = %d, want %d (err = %v)", got, tc.wantExit, err)
			}
			for _, want := range tc.wantOut {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout lacks %q:\n%s", want, stdout)
				}
			}
			if tc.wantExit == 0 && strings.TrimSpace(stdout) != "" {
				t.Errorf("no difference printed %q", stdout)
			}
			for _, request := range mock.Requests() {
				if !strings.HasPrefix(request, "GET ") {
					t.Errorf("diff sent %s", request)
				}
			}
		})
	}
}

func TestDiffBusinessUnitStrictManifestExits2(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	serveMarine(mock)
	path := env.CreateFile("bu.yaml", "apiVersion: qluster.ai/v1\nkind: BusinessUnit\nmetadata: {code: MAR}\nspec: {name: Marine, colour: blue}\n")

	_, _, err := execDiff(t, path)
	if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
	}
}
