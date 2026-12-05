package submit

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"gopkg.in/yaml.v3"
)

const statusPath = "/api/orgs/" + testOrgID + "/rule-revisions/status"

func TestRuleFileStatusReportsCatalogComparison(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status string
		diff   string
		args   []string
		exit   int
	}{
		{name: "in sync", status: "in_sync"},
		{name: "compact", status: "modified_without_bump", diff: "compact \\x1b[31m", exit: 1},
		{name: "full", status: "modified_without_bump", diff: "full \\x1b[31m", args: []string{"-v"}, exit: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mock := setupCheckEnv(t)
			file := writeTempRuleFile(t)
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			mock.RegisterHandler(http.MethodPost, statusPath, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["file_text"] != string(src) {
					t.Errorf("request = %#v, %v, want just the file_text", body, err)
				}
				rule := map[string]any{"name": "my-rule", "release": "1.0.0", "action": "unchanged", "status": tt.status,
					"revision_state": "enabled", "newest_enabled_release": "1.2.0", "default_release": "1.1.0"}
				if tt.exit != 0 {
					rule["action"] = "modified_without_bump"
					rule["diff"] = map[string]string{"base_release": "1.0.0", "compact": "compact \x1b[31m", "full": "full \x1b[31m"}
				}
				testutil.RespondJSON(w, http.StatusOK, map[string]any{"rules": []any{rule}})
			})

			args := append([]string{"--status", "-f", file}, tt.args...)
			stdout, stderr, err := runSubmitRulesSplit(t, args...)
			if got := qerrors.GetExitCode(err); got != tt.exit || (tt.exit == 1 && !errors.Is(err, qerrors.ErrDiffDifferences)) {
				t.Fatalf("exit %d (%v), want %d", got, err, tt.exit)
			}
			for _, want := range []string{"my-rule", tt.status, "enabled", "1.2.0", "1.1.0", tt.diff} {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout missing %q:\n%s", want, stdout)
				}
			}
			if strings.ContainsRune(stdout, '\x1b') {
				t.Errorf("stdout contains an unescaped terminal control: %q", stdout)
			}
			if got := mock.Requests(); stderr != "" || !slices.Equal(got, []string{"POST " + statusPath}) {
				t.Errorf("requests = %v, want just one status POST, stderr %q", got, stderr)
			}
		})
	}
}

func TestRuleFileStatusWritesOneListForDirectory(t *testing.T) {
	mock := setupCheckEnv(t)
	mock.RegisterHandler(http.MethodPost, statusPath, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			FileText string `json:"file_text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		testutil.RespondJSON(w, http.StatusOK, map[string]any{"rules": []any{map[string]any{
			"name": strings.TrimSpace(strings.TrimPrefix(body.FileText, "# ")), "release": "1.0.0", "status": "ahead",
			"action": "added", "diff": map[string]string{"base_release": "0.9.0", "compact": "compact", "full": "full"},
		}}})
	})
	dir := writeRuleDir(t)
	stdout, _, err := runSubmitRulesSplit(t, "--status", "-f", dir, "-o", "yaml")
	if !errors.Is(err, qerrors.ErrDiffDifferences) {
		t.Fatalf("exit = %d (%v), want reported differences", qerrors.GetExitCode(err), err)
	}
	var list struct {
		Kind  string `yaml:"kind"`
		Items []struct {
			Rules []struct {
				Name string `yaml:"name"`
				Diff struct {
					Compact string `yaml:"compact"`
					Full    string `yaml:"full"`
				} `yaml:"diff"`
			} `yaml:"rules"`
		} `yaml:"items"`
	}
	dec := yaml.NewDecoder(strings.NewReader(stdout))
	if err := dec.Decode(&list); err != nil {
		t.Fatalf("decode status List: %v\n%s", err, stdout)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		t.Fatalf("want one document, next decode = %v", err)
	}
	if list.Kind != "List" || len(list.Items) != 2 {
		t.Fatalf("want a status List with two results:\n%s", stdout)
	}
	for i, name := range []string{"a", "b"} {
		rules := list.Items[i].Rules
		if len(rules) != 1 || rules[0].Name != name || rules[0].Diff.Compact != "compact" || rules[0].Diff.Full != "full" {
			t.Errorf("item %d should contain %s and both diffs:\n%s", i, name, stdout)
		}
	}
}

func TestRuleFileStatusPreservesRequestErrors(t *testing.T) {
	for _, tt := range []struct {
		httpStatus int
		exit       int
		message    string
	}{
		{http.StatusForbidden, qerrors.ExitUnauthorized, "missing rule:list"},
		{http.StatusUnprocessableEntity, qerrors.ExitBadUsage, "invalid metadata"},
		{http.StatusNotFound, qerrors.ExitAPIIncompatible, "does not support 'qctl submit rules --status'"},
		{http.StatusMethodNotAllowed, qerrors.ExitAPIIncompatible, "does not support 'qctl submit rules --status'"},
	} {
		t.Run(http.StatusText(tt.httpStatus), func(t *testing.T) {
			mock := setupCheckEnv(t)
			mock.RegisterHandler(http.MethodPost, statusPath, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, tt.httpStatus, map[string]any{"detail": map[string]string{"msg": tt.message}})
			})
			stdout, _, err := runSubmitRulesSplit(t, "--status", "-f", writeTempRuleFile(t), "-o", "json")
			if got := qerrors.GetExitCode(err); got != tt.exit || err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("exit %d (%v), want %d and %q", got, err, tt.exit, tt.message)
			}
			if got := mock.Requests(); stdout != "" || !slices.Equal(got, []string{"POST " + statusPath}) {
				t.Errorf("stdout = %q, requests = %v, want only status POST", stdout, got)
			}
		})
	}
}

func TestRuleFileStatusRejectsSubmissionFlags(t *testing.T) {
	for _, flag := range []string{"--check", "--force", "--yes"} {
		t.Run(flag, func(t *testing.T) {
			mock := setupCheckEnv(t)
			_, _, err := runSubmitRulesSplit(t, "--status", flag, "-f", writeTempRuleFile(t))
			if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage || !strings.Contains(err.Error(), flag) {
				t.Fatalf("exit %d (%v), want bad usage naming %s", got, err, flag)
			}
			if got := mock.Requests(); len(got) != 0 {
				t.Errorf("requests = %v, want no requests", got)
			}
		})
	}
}
