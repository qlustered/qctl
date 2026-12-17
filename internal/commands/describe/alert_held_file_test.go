package describe

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"gopkg.in/yaml.v3"
)

func TestDescribeAlertShowsHeldEmailFromAddress(t *testing.T) {
	for name, address := range map[string]*string{
		"present": drPtr("sender@broker.example"),
		"absent":  nil,
		"empty":   drPtr(""),
	} {
		for _, verbosity := range []string{"-v=0", "-v=1"} {
			for _, format := range []string{"yaml", "json", "table"} {
				t.Run(name+"/"+verbosity+"/"+format, func(t *testing.T) {
					a := sampleAlertFull()
					a.IssueType = api.AlertTypeInboundEmailHeld
					// The sender alone must keep the body visible.
					a.Body = &api.AlertBodySchema{FromAddress: address}
					out := runDescribeAlert(t, a, "describe", "alert", "1", verbosity, "-o", format, "--max-column-width", "2000")
					if address == nil || *address == "" {
						if strings.Contains(out, "from_address") {
							t.Errorf("output includes an unset sender:\n%s", out)
						}
						return
					}
					if format == "table" {
						if !strings.Contains(out, `"from_address":"`+*address+`"`) {
							t.Errorf("table lacks the sender:\n%s", out)
						}
						return
					}
					var doc struct {
						Spec struct {
							Body map[string]any `yaml:"body"`
						} `yaml:"spec"`
					}
					if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
						t.Fatal(err)
					}
					if got := doc.Spec.Body["from_address"]; got != *address {
						t.Errorf("spec.body.from_address = %v, want %q", got, *address)
					}
				})
			}
		}
	}
}

// assertAlertBodyKey describes a at each verbosity and output format and checks
// that spec.body.<key> is want, or absent when want is "".
func assertAlertBodyKey(t *testing.T, a func() *api.AlertBodySchema, issueType api.AlertType, key, want string) {
	t.Helper()
	for _, verbosity := range []string{"-v=0", "-v=1"} {
		for _, format := range []string{"yaml", "json", "table"} {
			t.Run(verbosity+"/"+format, func(t *testing.T) {
				alert := sampleAlertFull()
				alert.IssueType = issueType
				alert.Body = a()
				out := runDescribeAlert(t, alert, "describe", "alert", "1", verbosity, "-o", format, "--max-column-width", "2000")
				if want == "" {
					if strings.Contains(out, key) {
						t.Errorf("output includes an unset %s:\n%s", key, out)
					}
					return
				}
				if format == "table" {
					if !strings.Contains(out, `"`+key+`":"`+want+`"`) {
						t.Errorf("table lacks %s %s:\n%s", key, want, out)
					}
					return
				}
				var doc struct {
					Spec struct {
						Body map[string]any `yaml:"body"`
					} `yaml:"spec"`
				}
				if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
					t.Fatal(err)
				}
				if got, _ := doc.Spec.Body[key].(string); got != want {
					t.Errorf("spec.body.%s = %v, want %q\n%s", key, doc.Spec.Body[key], want, out)
				}
			})
		}
	}
}

func TestDescribeAlertShowsHeldEmailReceivedAt(t *testing.T) {
	received := time.Date(2026, 5, 1, 12, 30, 0, 0, time.FixedZone("CEST", 2*60*60))
	for name, tc := range map[string]struct {
		at   *time.Time
		want string
	}{
		"present": {&received, "2026-05-01T10:30:00Z"},
		"absent":  {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			// The receipt time alone must keep the body visible.
			body := func() *api.AlertBodySchema { return &api.AlertBodySchema{ReceivedAt: tc.at} }
			assertAlertBodyKey(t, body, api.AlertTypeInboundEmailHeld, "received_at", tc.want)
		})
	}
}

func TestDescribeAlertShowsRoutingIntakeEndPeriodKey(t *testing.T) {
	var reason api.AlertBodySchema_Reason
	if err := reason.FromSeriesFileRoutingReason(api.SeriesFileRoutingReasonAfterIntakeEnd); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		body func() *api.AlertBodySchema
		want string
	}{
		"after_intake_end": {func() *api.AlertBodySchema {
			return &api.AlertBodySchema{Reason: &reason, PeriodKey: drPtr("2026-07"), IntakeEndPeriodKey: drPtr("2026-06")}
		}, "2026-06"},
		// The intake end alone must keep the body visible.
		"alone":  {func() *api.AlertBodySchema { return &api.AlertBodySchema{IntakeEndPeriodKey: drPtr("2026-06")} }, "2026-06"},
		"absent": {func() *api.AlertBodySchema { return &api.AlertBodySchema{Reason: &reason, PeriodKey: drPtr("2026-07")} }, ""},
		"empty":  {func() *api.AlertBodySchema { return &api.AlertBodySchema{IntakeEndPeriodKey: drPtr("")} }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			assertAlertBodyKey(t, tc.body, api.AlertTypeSeriesFileRouting, "intake_end_period_key", tc.want)
		})
	}
}

// A held file's row_drop_share keeps its precision in each describe view.
func TestDescribeAlertPrintsAHeldFilesRowDropShareAsSent(t *testing.T) {
	share := 0.123456789
	findings := []api.PreloadCheckFinding{{Reason: api.RowDrop, RowCount: drPtr(40), BaselineRowCount: drPtr(1000), RowDropShare: &share}}
	a := sampleAlertFull()
	a.IssueType = api.AlertTypePreloadCheckHeld
	a.Body = &api.AlertBodySchema{Findings: &findings}

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"default yaml": {[]string{"describe", "alert", "1"}, "row_drop_share: 0.123456789\n"},
		"verbose yaml": {[]string{"describe", "alert", "1", "-v"}, "row_drop_share: 0.123456789\n"},
		"json":         {[]string{"describe", "alert", "1", "-o", "json"}, `"row_drop_share": 0.123456789` + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			out := runDescribeAlert(t, a, tc.args...)
			if !strings.Contains(out, tc.want) {
				t.Errorf("output lacks %q:\n%s", tc.want, out)
			}
			if strings.Contains(out, "routed_period_key") {
				t.Errorf("row_drop finding carries period_mismatch keys:\n%s", out)
			}
		})
	}
}

// columns_no_longer_sent says what drop_columns_no_longer_sent recorded, so
// describe shows it at every verbosity and in every format.
func TestDescribeAlertShowsColumnsNoLongerSent(t *testing.T) {
	rule := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	a := sampleAlertFull()
	a.IssueType = api.AlertTypePreloadCheckHeld
	a.Body = &api.AlertBodySchema{ColumnsNoLongerSent: &api.ColumnsNoLongerSentSchema{
		Columns: []string{"fax", "pager"}, DisabledDatasetRuleIds: []uuid.UUID{rule},
	}}
	for _, args := range [][]string{
		{"describe", "alert", "1"}, {"describe", "alert", "1", "-v"}, {"describe", "alert", "1", "-o", "json"},
	} {
		t.Run(strings.Join(args[3:], " "), func(t *testing.T) {
			out := runDescribeAlert(t, a, args...)
			var doc struct {
				Spec struct {
					Body struct {
						ColumnsNoLongerSent struct {
							Columns                []string `yaml:"columns"`
							DisabledDatasetRuleIDs []string `yaml:"disabled_dataset_rule_ids"`
						} `yaml:"columns_no_longer_sent"`
					} `yaml:"body"`
				} `yaml:"spec"`
			}
			if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatal(err)
			}
			got := doc.Spec.Body.ColumnsNoLongerSent
			if strings.Join(got.Columns, ",") != "fax,pager" || len(got.DisabledDatasetRuleIDs) != 1 ||
				got.DisabledDatasetRuleIDs[0] != rule.String() {
				t.Errorf("spec.body.columns_no_longer_sent = %+v\n%s", got, out)
			}
		})
	}

	a.Body = &api.AlertBodySchema{ColumnsNoLongerSent: &api.ColumnsNoLongerSentSchema{
		Columns: []string{"fax"}, DisabledDatasetRuleIds: []uuid.UUID{},
	}}
	if out := runDescribeAlert(t, a, "describe", "alert", "1"); !strings.Contains(out, "disabled_dataset_rule_ids: []\n") {
		t.Errorf("no rule disabled must read as an empty list:\n%s", out)
	}
}

// heldReplacementAlert is an open preload_check_held alert with findings of
// the given reasons, linking the given files and offering actions.
func heldReplacementAlert(reasons []api.PreloadCheckReason, files []int, actions []api.AlertAction) alerts.AlertFull {
	a := sampleAlertFull()
	a.IssueType = api.AlertTypePreloadCheckHeld
	findings := make([]api.PreloadCheckFinding, 0, len(reasons))
	for _, r := range reasons {
		findings = append(findings, api.PreloadCheckFinding{Reason: r})
	}
	a.Body = &api.AlertBodySchema{Findings: &findings}
	if files != nil {
		links := make([]api.StoredItemToAlertSchema, 0, len(files))
		for _, id := range files {
			links = append(links, api.StoredItemToAlertSchema{StoredItemID: id})
		}
		a.StoredItemsToAlerts = &links
	}
	a.AlertActionsList = &actions
	return a
}

// An open held replacement points NEXT ACTIONS at get file-changes for its one
// linked file, with or without actions, in the table and YAML views.
func TestDescribeAlertPointsAHeldReplacementAtFileChanges(t *testing.T) {
	replaces := []api.PreloadCheckReason{api.RowDrop, api.ReplacesLoadedFile}
	for name, tc := range map[string]struct {
		files []int
		want  string
	}{
		"one file":   {[]int{42}, "qctl get file-changes 42\n"},
		"no link":    {nil, "qctl get file-changes <file-id>\n"},
		"empty list": {[]int{}, "qctl get file-changes <file-id>\n"},
		"two files":  {[]int{42, 43}, "qctl get file-changes <file-id>\n"},
	} {
		for branch, actions := range map[string][]api.AlertAction{
			"with actions": {api.AlertActionReleaseHeldFile, api.AlertActionRejectHeldFile},
			"no actions":   {},
		} {
			a := heldReplacementAlert(replaces, tc.files, actions)
			t.Run(name+"/"+branch+"/table", func(t *testing.T) {
				out := runDescribeAlert(t, a, "describe", "alert", "1", "-o", "table")
				want := "on a keyed mirror table, preview the replacement's changes, by key: " + tc.want
				if !strings.Contains(out, "\nNEXT ACTIONS\n") || !strings.Contains(out, want) {
					t.Errorf("footer lacks %q:\n%s", want, out)
				}
			})
			t.Run(name+"/"+branch+"/yaml", func(t *testing.T) {
				out := runDescribeAlert(t, a, "describe", "alert", "1")
				if want := "# on a keyed mirror table, preview the replacement's changes, by key: " + tc.want; !strings.Contains(out, want) {
					t.Errorf("footer lacks %q:\n%s", want, out)
				}
			})
		}
	}
}

// Without a replaces_loaded_file finding, or once the alert is resolved, the
// footer has no get file-changes line.
func TestDescribeAlertOmitsFileChangesOffAnOpenHeldReplacement(t *testing.T) {
	actions := []api.AlertAction{api.AlertActionReleaseHeldFile, api.AlertActionRejectHeldFile}
	resolved := heldReplacementAlert([]api.PreloadCheckReason{api.ReplacesLoadedFile}, []int{42}, actions)
	resolvedFlag := true
	resolved.Resolved = &resolvedFlag
	noBody := heldReplacementAlert(nil, []int{42}, actions)
	noBody.Body = nil
	otherType := heldReplacementAlert([]api.PreloadCheckReason{api.ReplacesLoadedFile}, []int{42}, actions)
	otherType.IssueType = api.AlertTypeInboundEmailHeld
	for name, a := range map[string]alerts.AlertFull{
		"other finding":    heldReplacementAlert([]api.PreloadCheckReason{api.RowDrop}, []int{42}, actions),
		"no findings":      heldReplacementAlert(nil, []int{42}, actions),
		"no body":          noBody,
		"resolved":         resolved,
		"other alert type": otherType,
	} {
		for _, format := range []string{"yaml", "table"} {
			t.Run(name+"/"+format, func(t *testing.T) {
				out := runDescribeAlert(t, a, "describe", "alert", "1", "-o", format)
				if strings.Contains(out, "file-changes") {
					t.Errorf("output points at get file-changes:\n%s", out)
				}
			})
		}
	}
}
