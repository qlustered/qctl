package alert

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"github.com/qlustered/qctl/internal/testutil"
)

// noColumnRefusal is the 422 atlas _validate_request_for_map_or_overwrite
// answers an overwrite_value without field_name_to_value on an issue that
// names no column.
const noColumnRefusal = "This issue names no column. Please pass field_name_to_value with the columns to write and their new values."

// fieldlessOverwriteAlert is open alert 9 of severity on table 42 that names
// no column, offering overwrite_value and delete_row.
func fieldlessOverwriteAlert(severity api.IssueSeverity) alerts.AlertFull {
	resolved := false
	actions := []api.AlertAction{api.AlertActionOverwriteValue, api.AlertActionDeleteRow}
	return alerts.AlertFull{
		ID:               9,
		DatasetID:        42,
		DatasetName:      "orders",
		IssueType:        api.AlertTypeUnknownBrand,
		Severity:         severity,
		Resolved:         &resolved,
		AlertActionsList: &actions,
	}
}

// namedOverwriteAlert is fieldlessOverwriteAlert naming the column brand.
func namedOverwriteAlert(severity api.IssueSeverity) alerts.AlertFull {
	a := fieldlessOverwriteAlert(severity)
	a.FieldName = strPtrForTest("brand")
	return a
}

// overwriteManifest is an AlertResolution of overwrite_value on alert 9 whose
// spec carries body after its action line.
func overwriteManifest(t *testing.T, body string) string {
	t.Helper()
	return writeManifest(t, fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  id: 9\nspec:\n  action: overwrite_value\n%s",
		pkgmanifest.APIVersionV1, alerts.AlertResolutionKind, body))
}

const columnMapSpec = "  ids: [7]\n  field_name_to_value:\n    brand: FIXED\n"

var overwriteSeverities = []api.IssueSeverity{api.IssueSeverityBlocker, api.IssueSeverityWarning}

func TestResolveFileSendsAColumnMapWithoutNewValue(t *testing.T) {
	for _, severity := range overwriteSeverities {
		for name, alert := range map[string]alerts.AlertFull{
			"no column":  fieldlessOverwriteAlert(severity),
			"one column": namedOverwriteAlert(severity),
		} {
			t.Run(string(severity)+", "+name, func(t *testing.T) {
				bodies, _ := captureResolve(t, alert)
				out, err := runAlertCommand(t, "alert", "resolve", "-f", overwriteManifest(t, columnMapSpec))
				if err != nil {
					t.Fatalf("resolve -f: %v\n%s", err, out)
				}
				if len(*bodies) != 1 {
					t.Fatalf("resolve requests = %d, want 1", len(*bodies))
				}
				body := (*bodies)[0]
				if !reflect.DeepEqual(body["field_name_to_value"], map[string]any{"brand": "FIXED"}) ||
					!reflect.DeepEqual(body["ids"], []any{float64(7)}) {
					t.Errorf("resolve body = %#v", body)
				}
				if body["new_value"] != nil {
					t.Errorf("a column map needs no dummy new_value, body = %#v", body)
				}
			})
		}
	}
}

func TestResolveSendsOverwriteValueFromRowFlags(t *testing.T) {
	for _, severity := range overwriteSeverities {
		t.Run(string(severity), func(t *testing.T) {
			bodies, _ := captureResolve(t, fieldlessOverwriteAlert(severity))
			out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "overwrite_value",
				"--row-id", "7", "--set", "brand=X")
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if len(*bodies) != 1 {
				t.Fatalf("resolve requests = %d, want 1", len(*bodies))
			}
			body := (*bodies)[0]
			if body["action"] != "overwrite_value" ||
				!reflect.DeepEqual(body["field_name_to_value"], map[string]any{"brand": "X"}) ||
				!reflect.DeepEqual(body["ids"], []any{float64(7)}) {
				t.Errorf("resolve body = %#v", body)
			}
			if body["new_value"] != nil {
				t.Errorf("--set sends no new_value, body = %#v", body)
			}
		})
	}
}

func TestWarningOverwriteValueOnAFieldlessAlertNeedsSet(t *testing.T) {
	bodies, _ := captureResolve(t, fieldlessOverwriteAlert(api.IssueSeverityWarning))
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "overwrite_value", "--row-id", "7")
	if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
		t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
	}
	if !strings.Contains(err.Error(), "--set") {
		t.Errorf("message must name --set, got %q", err)
	}
	if len(*bodies) != 0 {
		t.Errorf("resolve requests = %d, want none", len(*bodies))
	}
}

// A blocker's flag path leaves a missing value to the backend: its 422 keeps
// exit 2 and its message, and carries the action's note.
func TestBlockerOverwriteValueRelaysTheNoColumnRefusal(t *testing.T) {
	mock := newAlertTestEnv(t)
	registerGetAlert(mock, fieldlessOverwriteAlert(api.IssueSeverityBlocker))
	var sent map[string]any
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		testutil.RespondJSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": map[string]any{"msg": noColumnRefusal}})
	})
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "overwrite_value", "--row-id", "7")
	if err == nil {
		t.Fatal("want the backend's 422")
	}
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want %d: %v", code, qerrors.ExitBadUsage, err)
	}
	for _, want := range []string{noColumnRefusal, "note for action overwrite_value (from the backend)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error must carry %q, got %v", want, err)
		}
	}
	if !reflect.DeepEqual(sent["ids"], []any{float64(7)}) {
		t.Errorf("resolve body = %#v, want ids [7]", sent)
	}
}

// A named column keeps taking new_value, the empty string included.
func TestResolveFileSendsNewValueOnANamedColumn(t *testing.T) {
	for _, value := range []string{"FIXED", ""} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			bodies, _ := captureResolve(t, namedOverwriteAlert(api.IssueSeverityBlocker))
			out, err := runAlertCommand(t, "alert", "resolve", "-f",
				overwriteManifest(t, fmt.Sprintf("  ids: [7]\n  new_value: %q\n", value)))
			if err != nil {
				t.Fatalf("resolve -f: %v\n%s", err, out)
			}
			if len(*bodies) != 1 {
				t.Fatalf("resolve requests = %d, want 1", len(*bodies))
			}
			if got, ok := (*bodies)[0]["new_value"]; !ok || got != value {
				t.Errorf("new_value = %#v (sent: %v), want %q", got, ok, value)
			}
		})
	}
}

func TestResolveFileRefusesAnEmptyColumnInTheMap(t *testing.T) {
	bodies, _ := captureResolve(t, fieldlessOverwriteAlert(api.IssueSeverityBlocker))
	_, err := runAlertCommand(t, "alert", "resolve", "-f",
		overwriteManifest(t, "  ids: [7]\n  field_name_to_value:\n    \"\": FIXED\n"))
	if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
		t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
	}
	if !strings.Contains(err.Error(), "empty column") {
		t.Errorf("message must name the empty column, got %q", err)
	}
	if len(*bodies) != 0 {
		t.Errorf("resolve requests = %d, want none", len(*bodies))
	}
}

// createdProposal is the pending_review proposal the create route answers.
func createdProposal() api.ChangeProposalSchema {
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	alertID, tableID := 9, 42
	return api.ChangeProposalSchema{
		ID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), OrganizationID: uuid.MustParse(testOrgID),
		State: api.ChangeProposalStatePendingReview, Operation: api.ChangeReviewOperationAlertResolve,
		AlertItemID: &alertID, DatasetID: &tableID, AddressedAlertItemIds: []int{},
		Payload: map[string]any{"action": "overwrite_value"}, CreatedAt: at, UpdatedAt: at, VersionID: 1,
		AllowedActions: []api.ChangeProposalAction{},
	}
}

func TestProposeFileSendsAColumnMapWithoutNewValue(t *testing.T) {
	for _, severity := range overwriteSeverities {
		t.Run(string(severity), func(t *testing.T) {
			mock := newAlertTestEnv(t)
			registerGetAlert(mock, fieldlessOverwriteAlert(severity))
			var sent map[string]any
			mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/change-proposals", func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&sent)
				testutil.RespondJSON(w, http.StatusCreated, createdProposal())
			})
			out, err := runAlertCommand(t, "alert", "propose", "-f", overwriteManifest(t, columnMapSpec))
			if err != nil {
				t.Fatalf("propose -f: %v\n%s", err, out)
			}
			payload, _ := sent["payload"].(map[string]any)
			if !reflect.DeepEqual(payload["field_name_to_value"], map[string]any{"brand": "FIXED"}) ||
				!reflect.DeepEqual(payload["ids"], []any{float64(7)}) {
				t.Errorf("payload = %#v", payload)
			}
			if payload["new_value"] != nil {
				t.Errorf("a column map needs no dummy new_value, payload = %#v", payload)
			}
		})
	}
}
