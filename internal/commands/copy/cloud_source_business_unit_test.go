package copycmd_test

import (
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
)

// The copy template answers business_unit_id null, so a copy without --set
// business-unit-id is in no business unit; --set business-unit-id=<uuid>
// posts that unit, and a value that is not a UUID exits 2 before any request.
func TestCopyCloudSourceBusinessUnit(t *testing.T) {
	const unit = "0193c0de-0000-7000-8000-000000000004"
	for _, tc := range []struct {
		name string
		set  []string
		want string
	}{
		{"template's null", nil, ""},
		{"--set business-unit-id", []string{"--set", "business-unit-id=" + unit}, `"` + unit + `"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newCloudCopyEnv(t)
			e.template["business_unit_id"] = nil
			args := append([]string{"12", "--secrets-file", writeCloudSecretsFile(t, cloudCopySecretsFile), "--yes"}, tc.set...)
			if _, stderr, err := runCloudCopy(t, args...); err != nil {
				t.Fatalf("copy: %v; stderr: %s", err, stderr)
			}
			body := cloudCopyPOSTBody(t, e)
			got, sent := body["business_unit_id"]
			if tc.want == "" {
				if sent {
					t.Errorf("POST business_unit_id = %s, want it left out", got)
				}
				return
			}
			if string(got) != tc.want {
				t.Errorf("POST business_unit_id = %s, want %s", got, tc.want)
			}
		})
	}

	t.Run("not a UUID", func(t *testing.T) {
		e := newCloudCopyEnv(t)
		_, _, err := runCloudCopy(t, "12", "--set", "business-unit-id=MAR",
			"--secrets-file", writeCloudSecretsFile(t, cloudCopySecretsFile), "--yes")
		if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
			t.Fatalf("exit code = %d, want 2: %v", code, err)
		}
		if !strings.Contains(err.Error(), "business_unit_id") {
			t.Errorf("the error does not name business_unit_id: %v", err)
		}
		if requests := e.mock.Requests(); len(requests) > 0 {
			t.Errorf("a refused --set sent %v", requests)
		}
	})
}
