package change_proposal_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/qlustered/qctl/internal/api"
)

func TestEditClearsAddressedLists(t *testing.T) {
	for name, tc := range map[string]struct {
		flags  []string
		alerts interface{}
		submit bool
	}{
		"clear alerts": {
			flags: []string{"--clear-also-alerts"}, alerts: []interface{}{},
		},
		"replace alerts, a warning among them": {
			flags:  []string{"--also-alert", "10,56"},
			alerts: []interface{}{float64(10), float64(56)},
		},
		"clear and submit": {
			flags: []string{"--clear-also-alerts", "--submit"}, alerts: []interface{}{}, submit: true,
		},
		"false keeps the list": {
			flags: []string{"--clear-also-alerts=false", "--submit"}, submit: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newEnv(t)
			current := proposal(api.ChangeProposalStateDraft, 2)
			current.AddressedAlertItemIds = []int{10, 56}
			serveJSON(mock, "GET", proposalURL, http.StatusOK, current)
			got := captureJSON(mock, "PATCH", proposalURL, http.StatusOK, current)

			if _, _, err := run(t, append([]string{"change-proposal", "edit", proposalID.String()}, tc.flags...)...); err != nil {
				t.Fatalf("edit: %v", err)
			}
			for key, want := range map[string]interface{}{
				"addressed_alert_item_ids": tc.alerts,
				"version_id":               float64(2),
			} {
				if value, present := (*got)[key]; !present || !reflect.DeepEqual(value, want) {
					t.Errorf("%s = %#v (present %v), want %#v", key, value, present, want)
				}
			}
			if _, present := (*got)["addressed_warning_item_ids"]; present {
				t.Errorf("addressed_warning_item_ids sent: %v", *got)
			}
			if payload, sent := (*got)["payload"]; sent {
				t.Errorf("payload = %v, want none: the server keeps the stored one", payload)
			}
			if value, present := (*got)["submit"]; present != tc.submit || (present && value != true) {
				t.Errorf("submit = %v (present %v), want present %v", value, present, tc.submit)
			}
			if n := countRequests(mock, "GET"); n != 1 {
				t.Errorf("%d GETs, want only the proposal read", n)
			}
			if n := countRequests(mock, "PATCH"); n != 1 {
				t.Errorf("%d PATCHes, want one", n)
			}
		})
	}
}
