package paramflags

import (
	"fmt"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/spf13/cobra"
)

// AlertItemIDFlag is the flag name both data commands register.
const AlertItemIDFlag = "alert-item-id"

// isBadDataFlag is the derived flag for the get_data `is_bad_data` parameter,
// which a blocker's --alert-item-id is useless without. Derived, not
// hand-registered, on both commands — Derive maps the wire name through
// FlagNameForWire.
const isBadDataFlag = "is-bad-data"

// sharedFlag is cmdutil.AddSharedDataFlag's flag.
const sharedFlag = "shared"

// alertItemIDHelp is one line so it reads the same in both commands' --help.
const alertItemIDHelp = "Filter rows to those carrying this alert, blocker or warning (a blocker requires --is-bad-data)"

// RegisterAlertItemIDFlag hand-registers --alert-item-id.
//
// The spec declares alert_item_id as an `int | str` union, which oapi-codegen
// emits as a struct, so KindForField classifies it KindUnsupported and both
// commands keep it on their denylist. The value reaches the wire through
// datasets.WithAlertItemID.
func RegisterAlertItemIDFlag(cmd *cobra.Command) {
	cmdutil.RefInt(cmd.Flags(), AlertItemIDFlag, "alert", alertItemIDHelp)
}

// AlertItemIDFilter reads --alert-item-id back, returning (id, true, nil) when
// the user set it. It exits 2 for a non-positive id, and for a clean-rows
// request on a --shared table, whose alert CheckAlertItemOnCleanRows cannot
// look up.
func AlertItemIDFilter(cmd *cobra.Command) (int, bool, error) {
	id, ok, err := cmdutil.PositiveIDFlag(cmd, AlertItemIDFlag)
	if err != nil || !ok {
		return 0, false, err
	}
	isBadData, err := readIsBadData(cmd)
	if err != nil {
		return 0, false, err
	}
	if shared, _ := cmd.Flags().GetBool(sharedFlag); shared && !isBadData {
		return 0, false, qerrors.NewBadUsagef(
			"--%s on a --shared table requires --%s: qctl cannot look up a shared table's alert "+
				"to check it is a warning, and the backend drops a blocker's filter on a clean-rows request",
			AlertItemIDFlag, isBadDataFlag)
	}
	return id, true, nil
}

// CheckAlertItemOnCleanRows refuses, with exit 2, an --alert-item-id on a
// clean-rows request whose alert is a blocker. severityOf is called only for
// a clean-rows request with the flag set, and its error is returned as is.
//
// The backend does not refuse that request. Its filter (atlas
// data_controller/core.py get_filter_queries) matches a warning id against
// warning_item_ids_ on either table, but applies a blocker id only when
// is_bad_data is set, so a clean-rows request carrying a blocker id answers
// HTTP 200 with the whole unfiltered page.
func CheckAlertItemOnCleanRows(cmd *cobra.Command, severityOf func(id int) (api.IssueSeverity, error)) error {
	id, ok, err := cmdutil.PositiveIDFlag(cmd, AlertItemIDFlag)
	if err != nil || !ok {
		return err
	}
	isBadData, err := readIsBadData(cmd)
	if err != nil || isBadData {
		return err
	}
	severity, err := severityOf(id)
	if err != nil {
		return err
	}
	if severity == api.IssueSeverityWarning {
		return nil
	}
	return qerrors.NewBadUsagef(
		"--%s %d is a blocker, which only quarantine rows carry: add --%s "+
			"(the backend drops a blocker's filter on a clean-rows request instead of refusing it)",
		AlertItemIDFlag, id, isBadDataFlag)
}

// readIsBadData reads --is-bad-data, reporting a command that never registered
// it as an internal error rather than reading it back as false.
func readIsBadData(cmd *cobra.Command) (bool, error) {
	if cmd.Flags().Lookup(isBadDataFlag) == nil {
		return false, fmt.Errorf("internal error: flag --%s is not defined on %q",
			isBadDataFlag, cmd.CommandPath())
	}
	isBadData, err := cmd.Flags().GetBool(isBadDataFlag)
	if err != nil {
		return false, fmt.Errorf("failed to read --%s: %w", isBadDataFlag, err)
	}
	return isBadData, nil
}
