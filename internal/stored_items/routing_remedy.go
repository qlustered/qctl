package stored_items

import (
	"encoding/json"

	"github.com/qlustered/qctl/internal/api"
)

// Kinds of a routing remedy's action.
const (
	RoutingActionFixAndResend  = "fix_and_resend"
	RoutingActionAssignMonth   = "assign_month"
	RoutingActionUnlockMonth   = "unlock_month"
	RoutingActionOpenNewMonth  = "open_new_month"
	RoutingActionOpenNewerFile = "open_newer_file"
)

// FileRoutingRemedy is why a file waits for its reporting period and the
// caller's next step.
type FileRoutingRemedy struct {
	Reason    string             `yaml:"reason" json:"reason"`
	PeriodKey *string            `yaml:"period_key" json:"period_key"`
	Action    *FileRoutingAction `yaml:"action" json:"action"`
}

// FileRoutingAction is a routing remedy's step. PeriodKeys is set for
// open_new_month, DatasetID for unlock_month and StoredItemID for
// open_newer_file.
type FileRoutingAction struct {
	Kind         string   `yaml:"kind" json:"kind"`
	PeriodKeys   []string `yaml:"period_keys,omitempty" json:"period_keys,omitempty"`
	DatasetID    *int     `yaml:"dataset_id,omitempty" json:"dataset_id,omitempty"`
	StoredItemID *int     `yaml:"stored_item_id,omitempty" json:"stored_item_id,omitempty"`
}

// NewFileRoutingRemedy is the status form of p's routing remedy; nil for a nil
// p or a p without one.
func NewFileRoutingRemedy(p *FileProgress) *FileRoutingRemedy {
	if p == nil || p.RoutingRemedy == nil {
		return nil
	}
	r := p.RoutingRemedy
	return &FileRoutingRemedy{
		Reason:    string(r.Reason),
		PeriodKey: r.PeriodKey,
		Action:    newFileRoutingAction(r.Action),
	}
}

// newFileRoutingAction decodes a by its kind; nil for a nil a. An unknown or
// unreadable kind keeps only the kind, empty when unreadable.
func newFileRoutingAction(a *api.FileProgressRoutingRemedySchema_Action) *FileRoutingAction {
	if a == nil {
		return nil
	}
	var head struct {
		Kind string `json:"kind"`
	}
	if raw, err := a.MarshalJSON(); err == nil {
		_ = json.Unmarshal(raw, &head)
	}
	out := &FileRoutingAction{Kind: head.Kind}
	switch head.Kind {
	case RoutingActionOpenNewMonth:
		if v, err := a.AsFileProgressOpenNewMonthSchema(); err == nil {
			out.PeriodKeys = append([]string{}, v.PeriodKeys...)
		}
	case RoutingActionUnlockMonth:
		if v, err := a.AsFileProgressUnlockMonthSchema(); err == nil {
			out.DatasetID = &v.DatasetID
		}
	case RoutingActionOpenNewerFile:
		if v, err := a.AsFileProgressOpenNewerFileSchema(); err == nil {
			out.StoredItemID = &v.StoredItemID
		}
	}
	return out
}
