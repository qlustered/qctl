package change_proposal_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

func TestMetadataOnlyEditOmitsThePayload(t *testing.T) {
	for _, target := range []string{"blocker", "warning", "rule"} {
		t.Run(target, func(t *testing.T) {
			for _, args := range [][]string{
				{"--submit"},
				{"--also-alert", "10"},
				{"--clear-also-alerts"},
				{"--depends-on", holderID},
				{"--remove-depends-on"},
				{"--note", "Reviewed"},
				{"--remove-note"},
			} {
				t.Run(args[0], func(t *testing.T) {
					mock := newEnv(t)
					p := proposal(api.ChangeProposalStateDraft, 2)
					switch target {
					case "warning":
						p.AlertItemID = intPtr(55)
					case "rule":
						p = ruleProposal(api.ChangeProposalStateDraft, 2)
					}
					current := asJSON(t, p)
					current["masked_fields"] = []string{"customer_email"}
					serveJSON(mock, "GET", proposalURL, http.StatusOK, current)
					got := captureJSON(mock, "PATCH", proposalURL, http.StatusOK, p)

					_, _, err := run(t, append([]string{"change-proposal", "edit", proposalID.String()}, args...)...)
					wantExit(t, err, qerrors.ExitSuccess)
					if _, sent := (*got)["payload"]; sent || (*got)["version_id"] != float64(2) {
						t.Errorf("edit body = %v, want the version and no payload", *got)
					}
				})
			}
		})
	}
}

func TestEditRefusesToMergeMaskedParams(t *testing.T) {
	for _, args := range [][]string{{"--set-param", "threshold=8"}, {"--unset-param", "mode"}} {
		t.Run(args[0], func(t *testing.T) {
			mock := newEnv(t)
			current := asJSON(t, ruleProposal(api.ChangeProposalStateDraft, 2))
			current["masked_fields"] = []string{"customer_email"}
			serveJSON(mock, "GET", proposalURL, http.StatusOK, current)

			_, _, err := run(t, append([]string{"change-proposal", "edit", proposalID.String()}, args...)...)
			wantExit(t, err, qerrors.ExitBadUsage)
			if countRequests(mock, "PATCH") != 0 {
				t.Errorf("sent a PATCH: %v", mock.Requests())
			}
		})
	}
}

func TestEditCanReplaceMaskedPayload(t *testing.T) {
	for _, severity := range []string{"blocker", "warning"} {
		for _, useFile := range []bool{false, true} {
			t.Run(severity+"/file="+map[bool]string{true: "yes", false: "no"}[useFile], func(t *testing.T) {
				mock := newEnv(t)
				p := proposal(api.ChangeProposalStateDraft, 2)
				doc := mapValueDoc
				if severity == "warning" {
					// A warning's map_value takes no map_value_once.
					p.AlertItemID = intPtr(55)
					doc = strings.ReplaceAll(doc, `id: "9"`, `id: "55"`)
					doc = strings.ReplaceAll(doc, "  map_value_once: true\n", "")
					serveJSON(mock, "GET", warningURL, http.StatusOK, warningAlert(api.AlertActionMapValue, api.AlertActionIgnoreIssueForValue))
				} else {
					serveJSON(mock, "GET", alertURL, http.StatusOK, issueAlert(api.AlertActionMapValue, api.AlertActionIgnoreIssueForValue))
				}
				current := asJSON(t, p)
				current["masked_fields"] = []string{"customer_email"}
				current["payload"] = map[string]interface{}{"action": "map_value", "new_value": "MASKED_OLD_VALUE"}
				serveJSON(mock, "GET", proposalURL, http.StatusOK, current)
				got := captureJSON(mock, "PATCH", proposalURL, http.StatusOK, p)
				args := []string{"--action", "ignore_issue_for_value"}
				if useFile {
					args = []string{"-f", writeFile(t, doc)}
				}
				_, _, err := run(t, append([]string{"change-proposal", "edit", proposalID.String()}, args...)...)
				if err != nil {
					t.Fatal(err)
				}
				payload, _ := (*got)["payload"].(map[string]interface{})
				wantAction, wantValue := "ignore_issue_for_value", interface{}(nil)
				if useFile {
					wantAction, wantValue = "map_value", "1420"
				}
				if payload["action"] != wantAction || payload["new_value"] != wantValue || (*got)["version_id"] != float64(2) {
					t.Errorf("edit body = %v", *got)
				}
			})
		}
	}
}
