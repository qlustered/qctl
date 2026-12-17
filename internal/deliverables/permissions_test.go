package deliverables

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

func TestDeliverableForbiddenRequestsNameThePermission(t *testing.T) {
	id := uuid.MustParse(monthlyID)
	revision := "/api/orgs/" + testOrgID + "/deliverable-revisions/" + id.String()
	for _, tc := range []struct {
		name, method, path string
		call               func(*Client, string) error
	}{
		{"list", "GET", testPath, func(c *Client, _ string) error { _, err := c.List("token", ListParams{}); return err }},
		{"create", "POST", testPath, func(c *Client, _ string) error { _, err := c.Create("token", map[string]any{}); return err }},
		{"binding", "POST", revision + "/sheet-bindings", func(c *Client, _ string) error {
			_, err := c.CreateSheetBinding("token", id, map[string]any{})
			return err
		}},
		{"org template upload", "PUT", "/api/orgs/" + testOrgID + "/deliverable-skeletons/upload-url", func(c *Client, path string) error {
			_, err := c.UploadTemplate("token", nil, path)
			return err
		}},
		{"revision template upload", "PUT", revision + "/skeleton-upload-url", func(c *Client, path string) error {
			_, err := c.UploadTemplate("token", &id, path)
			return err
		}},
		{"org template finalize", "POST", "/api/orgs/" + testOrgID + "/deliverable-skeletons/finalize", func(c *Client, _ string) error {
			_, err := c.FinalizeTemplate("token", nil, 42, false)
			return err
		}},
		{"revision template finalize", "POST", revision + "/skeleton/finalize", func(c *Client, _ string) error {
			_, err := c.FinalizeTemplate("token", &id, 42, false)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := testutil.NewMockAPIServer()
			defer mock.Close()
			mock.RegisterHandler(tc.method, tc.path, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{
					"msg": "Permission denied", "error_code": "ACCESS_DENIED", "context": map[string]any{"resource": "deliverable"},
				}})
			})
			path := filepath.Join(t.TempDir(), "template.xlsx")
			if err := os.WriteFile(path, []byte("workbook"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := tc.call(NewClient(mock.URL(), testOrgID, 0), path)
			assertPermissionRefusal(t, err)
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Code != "ACCESS_DENIED" || apiErr.ContextString("resource") != "deliverable" {
				t.Errorf("API metadata lost: %#v", apiErr)
			}
			if got := len(mock.Requests()); got != 1 {
				t.Errorf("requests = %d, want 1", got)
			}
		})
	}
}

func TestDeliverablePermissionAdviceForCapturedAndNonJSONErrors(t *testing.T) {
	for _, body := range []string{`{"detail":"Permission denied"}`, "Forbidden by gateway", ""} {
		t.Run(body, func(t *testing.T) {
			mock := testutil.NewMockAPIServer()
			defer mock.Close()
			mock.RegisterHandler("GET", testPath, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(body))
			})
			c := NewClient(mock.URL(), testOrgID, 0)
			_, err := c.List("token", ListParams{})
			assertPermissionRefusal(t, err)
			apiClient, err := c.newAPIClient("token")
			if err != nil {
				t.Fatal(err)
			}
			_, err = apiClient.API.ListDeliverablesWithResponse(context.Background(), uuid.MustParse(testOrgID), &api.ListDeliverablesParams{})
			if err != nil {
				t.Fatal(err)
			}
			captured := wrapAPIError(apiClient, errors.New("generated response decode failed"), "list failed", "list_deliverables")
			assertPermissionRefusal(t, captured)
		})
	}
}

func assertPermissionRefusal(t *testing.T, err error) {
	t.Helper()
	if qerrors.GetExitCode(err) != qerrors.ExitUnauthorized {
		t.Fatalf("exit = %d, want 4; error = %v", qerrors.GetExitCode(err), err)
	}
	want := "This operation needs deliverable:admin, held by admin, agent, editor, member, ops; check your role with `qctl auth me`."
	if strings.Count(err.Error(), want) != 1 {
		t.Errorf("error = %q, want permission advice once", err)
	}
	var operational *apierror.OperationalError
	if !errors.As(err, &operational) || operational.StatusCode != http.StatusForbidden {
		t.Errorf("operational error lost: %#v", operational)
	}
}

// TestDeliverableTableAccessRefusalsKeepTheTableAndNoRoleNote: every route
// check_deliverable_tables_for_user guards (atlas capi/capi/auth/permissions.py)
// answers a caller already holding deliverable:admin, so its 403 keeps the
// table it names and gets no permission note.
func TestDeliverableTableAccessRefusalsKeepTheTableAndNoRoleNote(t *testing.T) {
	id := uuid.MustParse(monthlyID)
	revision := "/api/orgs/" + testOrgID + "/deliverable-revisions/" + id.String()
	runs := "/api/orgs/" + testOrgID + "/deliverable-runs/41"
	for _, tc := range []struct {
		name, method, path string
		call               func(*Client) error
	}{
		{"sheet binding create", "POST", revision + "/sheet-bindings", func(c *Client) error {
			_, err := c.CreateSheetBinding("token", id, map[string]any{})
			return err
		}},
		{"sheet binding patch", "PATCH", revision + "/sheet-bindings/" + monthlyID, func(c *Client) error {
			_, err := c.PatchSheetBinding("token", id, id, map[string]any{})
			return err
		}},
		{"cell binding create", "POST", revision + "/cell-bindings", func(c *Client) error {
			_, err := c.CreateCellBinding("token", id, map[string]any{})
			return err
		}},
		{"cell binding patch", "PATCH", revision + "/cell-bindings/" + monthlyID, func(c *Client) error {
			_, err := c.PatchCellBinding("token", id, id, map[string]any{})
			return err
		}},
		{"preview", "POST", revision + "/preview", func(c *Client) error {
			_, err := c.Preview("token", id, RunParams{}, 50)
			return err
		}},
		{"row filter report", "GET", revision + "/sheet-bindings/" + monthlyID + "/row-filter-report", func(c *Client) error {
			_, err := c.SheetRowFilterReport("token", id, id, "")
			return err
		}},
		{"readiness", "GET", runs + "/readiness", func(c *Client) error {
			_, err := c.Readiness("token", 41, ReadinessParams{})
			return err
		}},
		{"source override", "PATCH", runs + "/sources/7", func(c *Client) error {
			_, err := c.OverrideSource("token", 41, 7, 42, "late file")
			return err
		}},
		{"download", "GET", runs + "/download-url", func(c *Client) error {
			_, err := c.GetRunDownloadURL("token", 41)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := testutil.NewMockAPIServer()
			defer mock.Close()
			mock.RegisterHandler(tc.method, tc.path, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{
					"msg": "User is not authorized to access table 42", "title": "Error", "severity": "error",
					"error_code": apierror.CodeDeliverableTableAccessRequired, "error_id": "req-1",
				}})
			})
			err := tc.call(NewClient(mock.URL(), testOrgID, 0))
			if qerrors.GetExitCode(err) != qerrors.ExitUnauthorized {
				t.Fatalf("exit = %d, want 4; error = %v", qerrors.GetExitCode(err), err)
			}
			if want := "User is not authorized to access table 42\n(Code: DELIVERABLE_TABLE_ACCESS_REQUIRED, ID: req-1)"; !strings.Contains(err.Error(), want) {
				t.Errorf("error lacks %q:\n%v", want, err)
			}
			if strings.Contains(err.Error(), "This operation needs") {
				t.Errorf("error carries the role note:\n%v", err)
			}
			if got := len(mock.Requests()); got != 1 {
				t.Errorf("requests = %d, want 1", got)
			}
		})
	}
}

// A read-only token's 403 is not about the role, so it gets the login hint and
// no permission note.
func TestDeliverableReadOnlyTokenRefusalGetsNoRoleNote(t *testing.T) {
	id := uuid.MustParse(monthlyID)
	mock := testutil.NewMockAPIServer()
	defer mock.Close()
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/deliverable-revisions/"+monthlyID+"/sheet-bindings", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{
			"msg": "This token is read-only: it cannot change anything.", "title": "Error", "severity": "error",
			"error_code": apierror.CodeTokenReadOnly, "error_id": "req-1",
		}})
	})
	_, err := NewClient(mock.URL(), testOrgID, 0).CreateSheetBinding("token", id, map[string]any{})
	if qerrors.GetExitCode(err) != qerrors.ExitUnauthorized {
		t.Fatalf("exit = %d, want 4; error = %v", qerrors.GetExitCode(err), err)
	}
	want := "This token is read-only: it cannot change anything.\n(Code: AUTH_ERR_TOKEN_READ_ONLY, ID: req-1)\n" +
		"Hint: This login can only read."
	if !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "This operation needs") {
		t.Errorf("error = %v, want %q and no role note", err, want)
	}
}
