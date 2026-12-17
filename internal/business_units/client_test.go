package business_units //nolint:revive // Public package name matches the established resource domain.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const (
	testOrgID = "b2c3d4e5-f6a7-8901-bcde-f23456789012"
	unitsPath = "/api/orgs/" + testOrgID + "/business-units"
)

func testUnit(n int, code, name string) Unit {
	return Unit{
		ID:             uuid.MustParse(fmt.Sprintf("0193c0de-0000-7000-8000-%012d", n)),
		Code:           code,
		Name:           name,
		OrganizationID: uuid.MustParse(testOrgID),
		CreatedAt:      time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		UpdatedAt:      time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
	}
}

// serveUnits answers the list from units, at most pageCap rows a page
// whatever limit is asked for, and records each request's query.
func serveUnits(mock *testutil.MockAPIServer, units []Unit, pageCap int, withTotal bool) *[]string {
	var queries []string
	mock.RegisterHandler("GET", unitsPath, func(w http.ResponseWriter, r *http.Request) {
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
		body := Page{Results: append([]Unit{}, units[start:end]...), Page: &page}
		if withTotal {
			total := len(units)
			body.TotalRows = &total
		}
		testutil.RespondJSON(w, http.StatusOK, body)
	})
	return &queries
}

func newTestClient(t *testing.T) (*Client, *testutil.MockAPIServer) {
	t.Helper()
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	return NewClient(mock.URL(), testOrgID, 0), mock
}

func fiveUnits() []Unit {
	return []Unit{
		testUnit(1, "AVI", "Aviation"),
		testUnit(2, "CAS", "Casualty"),
		testUnit(3, "ENG", "Energy"),
		testUnit(4, "MAR", "Marine"),
		testUnit(5, "PRO", "Property"),
	}
}

func TestResolveReadsPagesUntilTheCodeAppears(t *testing.T) {
	c, mock := newTestClient(t)
	c.lookupLimit = 2
	queries := serveUnits(mock, fiveUnits(), 2, true)

	unit, err := c.Resolve("token", "PRO")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if unit.Name != "Property" {
		t.Errorf("unit = %+v, want PRO", unit)
	}
	want := []string{"page=1&limit=2", "page=2&limit=2", "page=3&limit=2"}
	if strings.Join(*queries, " ") != strings.Join(want, " ") {
		t.Errorf("queries = %v, want %v", *queries, want)
	}
}

func TestResolveTakesAUUIDAsAnID(t *testing.T) {
	c, mock := newTestClient(t)
	units := fiveUnits()
	serveUnits(mock, units, 1000, true)

	unit, err := c.Resolve("token", units[2].ID.String())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if unit.Code != "ENG" {
		t.Errorf("unit = %+v, want ENG", unit)
	}
}

// A server that pages more finely than the lookup asks still has every page
// read while its total says rows remain.
func TestResolveFollowsTheTotalPastACappedPage(t *testing.T) {
	c, mock := newTestClient(t)
	queries := serveUnits(mock, fiveUnits(), 2, true)

	unit, err := c.Resolve("token", "MAR")
	if err != nil || unit == nil || unit.Code != "MAR" {
		t.Fatalf("Resolve = %+v, %v", unit, err)
	}
	if len(*queries) != 2 {
		t.Errorf("queries = %v, want two pages", *queries)
	}
}

func TestResolveUnknownRefIsNotFound(t *testing.T) {
	cases := map[string]string{
		"code":                  "NOPE",
		"id":                    "0193c0de-0000-7000-8000-999999999999",
		"36 characters, no id":  "not-a-uuid-but-thirty-six-characters",
		"a code shaped like id": "0193c0de00007000800099999999999999",
	}
	for name, ref := range cases {
		t.Run(name, func(t *testing.T) {
			c, mock := newTestClient(t)
			c.lookupLimit = 2
			queries := serveUnits(mock, fiveUnits(), 2, true)

			_, err := c.Resolve("token", ref)
			if got := qerrors.GetExitCode(err); got != qerrors.ExitNotFound {
				t.Fatalf("exit = %d, want %d (err = %v)", got, qerrors.ExitNotFound, err)
			}
			if !strings.Contains(err.Error(), ref) {
				t.Errorf("error does not name %q: %v", ref, err)
			}
			if len(*queries) != 3 {
				t.Errorf("queries = %v, want every page read", *queries)
			}
		})
	}
}

func TestFindStopsOnAShortPageWithoutATotal(t *testing.T) {
	c, mock := newTestClient(t)
	c.lookupLimit = 2
	queries := serveUnits(mock, fiveUnits(), 2, false)

	unit, err := c.ByCode("token", "NOPE")
	if err != nil || unit != nil {
		t.Fatalf("ByCode = %+v, %v; want nil, nil", unit, err)
	}
	if len(*queries) != 3 {
		t.Errorf("queries = %v, want three pages", *queries)
	}
}

func TestAllReturnsEveryUnitInOrder(t *testing.T) {
	c, mock := newTestClient(t)
	c.lookupLimit = 2
	serveUnits(mock, fiveUnits(), 2, true)

	units, err := c.All("token")
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	var codes []string
	for _, u := range units {
		codes = append(codes, u.Code)
	}
	if got := strings.Join(codes, ","); got != "AVI,CAS,ENG,MAR,PRO" {
		t.Errorf("codes = %s", got)
	}
}

func TestMatchReadsARefAsResolveDoes(t *testing.T) {
	units := fiveUnits()
	if got := Match(units, "ENG"); got == nil || got.Code != "ENG" {
		t.Errorf("Match by code = %+v", got)
	}
	if got := Match(units, units[3].ID.String()); got == nil || got.Code != "MAR" {
		t.Errorf("Match by id = %+v", got)
	}
	if got := Match(units, "eng"); got != nil {
		t.Errorf("Match is case-sensitive, got %+v", got)
	}
}

func TestNotFoundNamesEachRef(t *testing.T) {
	err := NotFound("NOPE", "0193c0de-0000-7000-8000-999999999999")
	if got := qerrors.GetExitCode(err); got != qerrors.ExitNotFound {
		t.Fatalf("exit = %d, want %d", got, qerrors.ExitNotFound)
	}
	for _, want := range []string{`no business unit has code "NOPE"`, "no business unit has id 0193c0de-0000-7000-8000-999999999999"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}

func TestListSendsPageAndLimit(t *testing.T) {
	c, mock := newTestClient(t)
	queries := serveUnits(mock, fiveUnits(), 1000, true)

	page, err := c.List("token", 2, 3)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Results) != 2 || page.Results[0].Code != "MAR" {
		t.Errorf("page = %+v", page.Results)
	}
	if got := (*queries)[0]; got != "page=2&limit=3" {
		t.Errorf("query = %s", got)
	}
}
