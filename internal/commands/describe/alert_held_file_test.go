package describe

import (
	"strings"
	"testing"
	"time"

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
