package paramflags

import (
	"errors"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/spf13/cobra"
)

func alertItemCmd(withIsBadData bool) *cobra.Command {
	cmd := &cobra.Command{Use: "data"}
	RegisterAlertItemIDFlag(cmd)
	if withIsBadData {
		cmd.Flags().Bool(isBadDataFlag, false, "")
	}
	return cmd
}

func TestAlertItemIDFilterUnsetIsNotAnError(t *testing.T) {
	id, ok, err := AlertItemIDFilter(alertItemCmd(true))
	if err != nil || ok || id != 0 {
		t.Errorf("unset = (%d, %v, %v), want (0, false, nil)", id, ok, err)
	}
}

// On a --shared table qctl cannot look the alert up, so a clean-rows filter
// is refused before any request; with --is-bad-data it is read back.
func TestAlertItemIDFilterRefusesASharedTablesCleanRows(t *testing.T) {
	cmd := alertItemCmd(true)
	cmd.Flags().Bool(sharedFlag, false, "")
	for _, set := range [][2]string{{AlertItemIDFlag, "8817"}, {sharedFlag, "true"}} {
		if err := cmd.Flags().Set(set[0], set[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := AlertItemIDFilter(cmd); qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want 2 (err: %v)", qerrors.GetExitCode(err), err)
	}

	if err := cmd.Flags().Set(isBadDataFlag, "true"); err != nil {
		t.Fatal(err)
	}
	id, ok, err := AlertItemIDFilter(cmd)
	if err != nil || !ok || id != 8817 {
		t.Errorf("with --is-bad-data = (%d, %v, %v), want (8817, true, nil)", id, ok, err)
	}
}

func TestCheckAlertItemOnCleanRows(t *testing.T) {
	lookupErr := errors.New("lookup failed")
	for _, tc := range []struct {
		name        string
		isBadData   bool
		severity    api.IssueSeverity
		lookupErr   error
		wantCode    int
		wantLookups int
	}{
		{"warning on clean rows", false, api.IssueSeverityWarning, nil, 0, 1},
		{"blocker on clean rows", false, api.IssueSeverityBlocker, nil, qerrors.ExitBadUsage, 1},
		{"lookup error", false, "", lookupErr, qerrors.GetExitCode(lookupErr), 1},
		{"quarantine rows", true, api.IssueSeverityBlocker, nil, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := alertItemCmd(true)
			if err := cmd.Flags().Set(AlertItemIDFlag, "8817"); err != nil {
				t.Fatal(err)
			}
			if tc.isBadData {
				if err := cmd.Flags().Set(isBadDataFlag, "true"); err != nil {
					t.Fatal(err)
				}
			}
			lookups := 0
			err := CheckAlertItemOnCleanRows(cmd, func(id int) (api.IssueSeverity, error) {
				lookups++
				if id != 8817 {
					t.Errorf("looked up %d, want 8817", id)
				}
				return tc.severity, tc.lookupErr
			})
			if code := qerrors.GetExitCode(err); code != tc.wantCode || (tc.wantCode != 0) != (err != nil) {
				t.Errorf("err = %v (exit %d), want exit %d", err, code, tc.wantCode)
			}
			if tc.lookupErr != nil && !errors.Is(err, tc.lookupErr) {
				t.Errorf("err = %v, want the lookup's own error", err)
			}
			if lookups != tc.wantLookups {
				t.Errorf("lookups = %d, want %d", lookups, tc.wantLookups)
			}
		})
	}
}

// An unset flag costs no lookup.
func TestCheckAlertItemOnCleanRowsUnset(t *testing.T) {
	err := CheckAlertItemOnCleanRows(alertItemCmd(true), func(int) (api.IssueSeverity, error) {
		t.Error("looked up an alert the user never named")
		return "", nil
	})
	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

// A command that never registered --is-bad-data would otherwise read it back as
// false and refuse every --alert-item-id with advice the user cannot act on.
// That is a wiring bug, not a usage error, so it must not exit 2.
func TestAlertItemIDFilterReportsAMissingIsBadDataFlag(t *testing.T) {
	cmd := alertItemCmd(false)
	if err := cmd.Flags().Set(AlertItemIDFlag, "8817"); err != nil {
		t.Fatal(err)
	}
	_, _, err := AlertItemIDFilter(cmd)
	if err == nil {
		t.Fatal("expected an internal error")
	}
	if !strings.Contains(err.Error(), "internal error") {
		t.Errorf("error = %v, want an internal-error report", err)
	}
	if code := qerrors.GetExitCode(err); code == 2 {
		t.Errorf("a wiring bug must not read as a usage error (exit 2): %v", err)
	}
}
