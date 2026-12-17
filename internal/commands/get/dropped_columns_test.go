package get

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/stored_items"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const droppedColumnsRoute = "/api/orgs/" + testOrgID + "/stored-items/311/dropped-columns"

// droppedColumnsPage is page 1 of 3 columns at limit 2, shaped as atlas's
// list_dropped_columns answers staff: Notes (internal), with no clean name,
// dropped by a table word with no provenance; Fax dropped by a table name
// entry with provenance and by a cloud source's entry with none, one alert
// each.
const droppedColumnsPage = `{"next":null,"previous":null,"page":1,"total_rows":3,"msg":"","scanned":true,"results":[` +
	`{"field_name":null,"header":"Notes (internal)","position":1,"rows":2,` +
	`"sources":[{"kind":"word","scope":"table","owner_id":7,"entry":"internal","provenance":null}],"alert_ids":[12]},` +
	`{"field_name":"fax","header":"Fax","position":3,"rows":7,"sources":[` +
	`{"kind":"name","scope":"table","owner_id":7,"entry":"Fax","provenance":{` +
	`"added_by_user_id":"cccc0000-0000-0000-0000-000000000003","added_by_name":"Ana B",` +
	`"added_at":"2026-11-01T08:30:00Z","reason":"Free\ntext","origin":"unexpected_field_drop"}},` +
	`{"kind":"name","scope":"intake","owner_id":42,"entry":"fax","provenance":null}],"alert_ids":[11,13]}]}`

// droppedColumnsExternalPage is what atlas answers an external user for the
// same file: sources and alert_ids null.
const droppedColumnsExternalPage = `{"next":null,"previous":null,"page":1,"total_rows":2,"msg":"","scanned":true,"results":[` +
	`{"field_name":null,"header":"Notes (internal)","position":1,"rows":2,"sources":null,"alert_ids":null},` +
	`{"field_name":"fax","header":"Fax","position":3,"rows":7,"sources":null,"alert_ids":null}]}`

const droppedColumnsUnscanned = `{"next":null,"previous":null,"page":1,"total_rows":0,"msg":"","scanned":false,"results":[]}`

const droppedColumnsNoneDropped = `{"next":null,"previous":null,"page":1,"total_rows":0,"msg":"","scanned":true,"results":[]}`

type droppedColumnsEnv struct {
	mock    *testutil.MockAPIServer
	queries []url.Values
	status  int
	resp    string
}

func newDroppedColumnsEnv(t *testing.T) *droppedColumnsEnv {
	t.Helper()
	te := testutil.NewTestEnv(t)
	t.Cleanup(te.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	key, _ := config.NormalizeEndpointKey(mock.Server.URL)
	te.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	te.SetupCredential(key, testOrgID, "test-token")

	e := &droppedColumnsEnv{mock: mock, status: http.StatusOK, resp: droppedColumnsPage}
	mock.RegisterHandler("GET", droppedColumnsRoute, func(w http.ResponseWriter, r *http.Request) {
		e.queries = append(e.queries, r.URL.Query())
		if e.status != http.StatusOK {
			testutil.RespondError(w, e.status, "refused")
			return
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(e.resp))
	})
	return e
}

func runGetDroppedColumns(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newTestRootCmd()
	root.PersistentFlags().String("columns", "", "")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "")
	})
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewDroppedColumnsCommand())
	root.AddCommand(getCmd)
	cmdutil.TypeArgsErrors(root)
	cmdutil.StripKindRefs(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"get", "dropped-columns"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func decodeDroppedColumnsList(t *testing.T, format, out string) map[string]any {
	t.Helper()
	var list map[string]any
	var err error
	if format == "yaml" {
		err = yaml.Unmarshal([]byte(out), &list)
	} else {
		err = json.Unmarshal([]byte(out), &list)
	}
	if err != nil {
		t.Fatalf("-o %s does not decode: %v\n%s", format, err, out)
	}
	return list
}

func TestGetDroppedColumns_Table(t *testing.T) {
	e := newDroppedColumnsEnv(t)

	out, stderr, err := runGetDroppedColumns(t, "311")
	if err != nil {
		t.Fatalf("get dropped-columns: %v\n%s", err, stderr)
	}
	for _, want := range []string{
		"POSITION", "HEADER", "FIELD", "ROWS", "DROPPED-BY", "ENTRY", "ADDED-BY", "REASON", "ALERT",
		"Notes (internal)", "table word", "internal",
		"table name", "Ana B", "Free text", "11",
		"cloud-source/42 name", "13",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ORIGIN") || strings.Contains(out, "unexpected_field_drop") {
		t.Errorf("ORIGIN is a -v column:\n%s", out)
	}
	if len(e.queries) != 1 || e.queries[0].Get("page") != "1" || e.queries[0].Get("limit") != "50" {
		t.Errorf("queries = %v, want one with page 1 and limit 50", e.queries)
	}
	if strings.Contains(stderr, "restricted") || strings.Contains(stderr, "never scanned") {
		t.Errorf("stderr = %q, want no restricted or unscanned note", stderr)
	}
}

func TestGetDroppedColumns_VerboseAddsAddedAndOrigin(t *testing.T) {
	newDroppedColumnsEnv(t)

	out, stderr, err := runGetDroppedColumns(t, "311", "-v")
	if err != nil {
		t.Fatalf("get dropped-columns -v: %v\n%s", err, stderr)
	}
	for _, want := range []string{"ADDED", "ORIGIN", "unexpected_field_drop"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// The route sends no next link, so the following page comes from total_rows.
func TestGetDroppedColumns_PagesAcrossTheTotal(t *testing.T) {
	e := newDroppedColumnsEnv(t)
	e.resp = strings.Replace(droppedColumnsPage, `"page":1`, `"page":2`, 1)

	_, stderr, err := runGetDroppedColumns(t, "file/311", "--page", "2", "--limit", "1")
	if err != nil {
		t.Fatalf("get dropped-columns: %v\n%s", err, stderr)
	}
	if len(e.queries) != 1 || e.queries[0].Get("page") != "2" || e.queries[0].Get("limit") != "1" {
		t.Errorf("queries = %v, want page 2 and limit 1", e.queries)
	}
	if !strings.Contains(stderr, "Showing 2-2 of 3 dropped columns") || !strings.Contains(stderr, "use --page 3.") {
		t.Errorf("stderr = %q, want a page-3 hint over the total of 3", stderr)
	}

	out, _, err := runGetDroppedColumns(t, "311", "--page", "2", "--limit", "2", "-o", "json")
	if err != nil {
		t.Fatalf("get dropped-columns -o json: %v", err)
	}
	list := decodeDroppedColumnsList(t, "json", out)
	if numberOf(list["page"]) != 2 || numberOf(list["limit"]) != 2 || numberOf(list["total"]) != 3 || list["next_page"] != nil {
		t.Errorf("list = %v, want page 2 of limit 2 over 3 with no next page", list)
	}
}

func TestGetDroppedColumns_UnscannedIsNotEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, resp, wantStderr string
		wantScanned            bool
	}{
		{"never scanned", droppedColumnsUnscanned, "File 311 was never scanned for dropped columns", false},
		{"scanned, nothing dropped", droppedColumnsNoneDropped, "No dropped columns", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newDroppedColumnsEnv(t)
			e.resp = tc.resp

			out, stderr, err := runGetDroppedColumns(t, "311")
			if err != nil {
				t.Fatalf("get dropped-columns: %v", err)
			}
			if out != "" || !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("stdout %q, stderr %q, want stderr to hold %q", out, stderr, tc.wantStderr)
			}
			if tc.wantScanned == strings.Contains(stderr, "never scanned") {
				t.Errorf("stderr %q misreports whether the file was scanned", stderr)
			}

			for _, format := range []string{"json", "yaml"} {
				out, _, err := runGetDroppedColumns(t, "311", "-o", format)
				if err != nil {
					t.Fatalf("-o %s: %v", format, err)
				}
				list := decodeDroppedColumnsList(t, format, out)
				items, ok := list["items"].([]any)
				if list["scanned"] != tc.wantScanned || !ok || len(items) != 0 {
					t.Errorf("-o %s = %v, want scanned %v and empty items", format, list, tc.wantScanned)
				}
			}
		})
	}
}

func TestGetDroppedColumns_ExternalUserSeesRestrictedCells(t *testing.T) {
	e := newDroppedColumnsEnv(t)
	e.resp = droppedColumnsExternalPage

	out, stderr, err := runGetDroppedColumns(t, "311")
	if err != nil {
		t.Fatalf("get dropped-columns: %v\n%s", err, stderr)
	}
	restrictedRows := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "(restricted)") {
			restrictedRows++
		}
	}
	if restrictedRows != 2 || !strings.Contains(out, "Fax") || !strings.Contains(out, "Notes (internal)") {
		t.Errorf("output = %q, want a header and one (restricted) row per column", out)
	}
	if !strings.Contains(stderr, "external user") {
		t.Errorf("stderr = %q, want the restricted note", stderr)
	}

	for _, format := range []string{"json", "yaml"} {
		out, _, err := runGetDroppedColumns(t, "311", "-o", format)
		if err != nil {
			t.Fatalf("-o %s: %v", format, err)
		}
		list := decodeDroppedColumnsList(t, format, out)
		items, _ := list["items"].([]any)
		if len(items) != 2 {
			t.Fatalf("-o %s items = %v, want two", format, items)
		}
		first, _ := items[0].(map[string]any)
		sources, hasSources := first["sources"]
		alerts, hasAlerts := first["alert_ids"]
		if !hasSources || sources != nil || !hasAlerts || alerts != nil {
			t.Errorf("-o %s first item = %v, want sources and alert_ids present and null", format, first)
		}
	}
}

func TestGetDroppedColumns_JSONAndYAMLPassTheRecordsThrough(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			newDroppedColumnsEnv(t)
			out, stderr, err := runGetDroppedColumns(t, "311", "--limit", "2", "-o", format)
			if err != nil {
				t.Fatalf("get dropped-columns -o %s: %v\n%s", format, err, stderr)
			}
			list := decodeDroppedColumnsList(t, format, out)
			items, _ := list["items"].([]any)
			if list["kind"] != "List" || list["scanned"] != true || numberOf(list["total"]) != 3 || len(items) != 2 {
				t.Fatalf("list = %v, want a scanned List of the two records over 3", list)
			}
			if numberOf(list["next_page"]) != 2 {
				t.Errorf("next_page = %v, want 2", list["next_page"])
			}
			first, _ := items[0].(map[string]any)
			if name, ok := first["field_name"]; !ok || name != nil {
				t.Errorf("first item = %v, want field_name present and null", first)
			}
			second, _ := items[1].(map[string]any)
			sources, _ := second["sources"].([]any)
			alerts, _ := second["alert_ids"].([]any)
			if len(sources) != 2 || len(alerts) != 2 || numberOf(alerts[1]) != 13 {
				t.Fatalf("second item = %v, want two sources and alerts [11 13]", second)
			}
			named, _ := sources[0].(map[string]any)
			prov, _ := named["provenance"].(map[string]any)
			if prov["reason"] != "Free\ntext" || prov["added_by_name"] != "Ana B" || prov["origin"] != "unexpected_field_drop" {
				t.Errorf("provenance = %v, want the API record unprojected", prov)
			}
			intake, _ := sources[1].(map[string]any)
			if p, ok := intake["provenance"]; !ok || p != nil {
				t.Errorf("intake source = %v, want provenance present and null", intake)
			}
		})
	}
}

func TestGetDroppedColumns_BadArgsSendNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"name":           {"orders.csv"},
		"zero":           {"0"},
		"table ref":      {"table/311"},
		"limit too high": {"311", "--limit", "101"},
		"page zero":      {"311", "--page", "0"},
		"no file":        {},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDroppedColumnsEnv(t)
			_, _, err := runGetDroppedColumns(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitBadUsage, err)
			}
			if reqs := e.mock.Requests(); len(reqs) != 0 {
				t.Errorf("sent %v, want no request", reqs)
			}
		})
	}
}

func TestGetDroppedColumns_ErrorStatusesExitWithTheirCodes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   int
	}{
		{"unknown file", http.StatusNotFound, qerrors.ExitNotFound},
		{"not granted", http.StatusForbidden, qerrors.ExitUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newDroppedColumnsEnv(t)
			e.status = tc.status
			_, _, err := runGetDroppedColumns(t, "311")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Errorf("exit %d, want %d (err %v)", code, tc.want, err)
			}
		})
	}
}

func TestDroppedColumnRows_SourcesProvenanceAndAlerts(t *testing.T) {
	var list stored_items.DroppedColumnList
	if err := json.Unmarshal([]byte(droppedColumnsPage), &list); err != nil {
		t.Fatal(err)
	}
	hidden := `{"field_name":"old_notes","header":"Old notes","position":5,"rows":1,` +
		`"sources":[{"kind":"hidden_column","scope":null,"owner_id":7,"entry":"old_notes","provenance":null}],"alert_ids":[]}`
	var c stored_items.DroppedColumn
	if err := json.Unmarshal([]byte(hidden), &c); err != nil {
		t.Fatal(err)
	}
	rows := droppedColumnRows(append(list.Results, c))
	if len(rows) != 4 {
		t.Fatalf("rows = %+v, want one per source", rows)
	}
	want := []droppedColumnRow{
		{Position: 1, Header: "Notes (internal)", Field: "-", Rows: 2, DroppedBy: "table word", Entry: "internal",
			AddedBy: "-", Added: "-", Origin: "-", Reason: "-", Alert: "12"},
		{Position: 3, Header: "Fax", Field: "fax", Rows: 7, DroppedBy: "table name", Entry: "Fax",
			AddedBy: "Ana B", Added: rows[1].Added, Origin: "unexpected_field_drop", Reason: "Free text", Alert: "11"},
		{Position: 3, Header: "Fax", Field: "fax", Rows: 7, DroppedBy: "cloud-source/42 name", Entry: "fax",
			AddedBy: "-", Added: "-", Origin: "-", Reason: "-", Alert: "13"},
		{Position: 5, Header: "Old notes", Field: "old_notes", Rows: 1, DroppedBy: "deleted column", Entry: "old_notes",
			AddedBy: "-", Added: "-", Origin: "-", Reason: "-", Alert: "-"},
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
	if rows[1].Added == "-" || rows[1].Added == "" {
		t.Errorf("row 1 ADDED = %q, want a relative time", rows[1].Added)
	}
}

func TestProvenanceCells_AnAdderWithoutANameShowsTheUserID(t *testing.T) {
	var s stored_items.DroppedColumnSource
	if err := json.Unmarshal([]byte(`{"kind":"name","scope":"file","owner_id":311,"entry":"Fax","provenance":{`+
		`"added_by_user_id":"cccc0000-0000-0000-0000-000000000003","added_by_name":null,`+
		`"added_at":"2026-11-01T08:30:00Z","reason":"  ","origin":"intake_edit"}}`), &s); err != nil {
		t.Fatal(err)
	}
	addedBy, _, origin, reason := provenanceCells(s.Provenance)
	if addedBy != "cccc0000-0000-0000-0000-000000000003" || origin != "intake_edit" || reason != "-" {
		t.Errorf("cells = %q, %q, %q", addedBy, origin, reason)
	}
	if got := droppedBy(s); got != "file name" {
		t.Errorf("droppedBy = %q, want file name", got)
	}
}

// A blank header is in no ignore list, with or without an intake.
func TestDroppedBy_PositionAndBlankHeader(t *testing.T) {
	for source, want := range map[string]string{
		`{"kind":"position","scope":"intake","owner_id":42,"entry":"C","provenance":null,"duplicate_entries":["3"]}`: "cloud-source/42 position",
		`{"kind":"blank_header","scope":"intake","owner_id":42,"entry":"4","provenance":null}`:                       "blank header",
		`{"kind":"blank_header","scope":null,"owner_id":7,"entry":"4","provenance":null}`:                            "blank header",
	} {
		var s stored_items.DroppedColumnSource
		if err := json.Unmarshal([]byte(source), &s); err != nil {
			t.Fatal(err)
		}
		if got := droppedBy(s); got != want {
			t.Errorf("droppedBy(%s) = %q, want %q", source, got, want)
		}
	}
}
