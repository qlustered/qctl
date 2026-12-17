package alerts

import (
	"github.com/qlustered/qctl/internal/api"
)

// DroppedColumnSourceInfo is what drops a dropped_column_data alert's
// columns, as the alert body's source names it. DuplicateEntries are the
// other entries of the source's list for the same column.
type DroppedColumnSourceInfo struct {
	Kind             string   `yaml:"kind" json:"kind"`
	Scope            string   `yaml:"scope,omitempty" json:"scope,omitempty"`
	OwnerID          int      `yaml:"owner_id" json:"owner_id"`
	Entry            string   `yaml:"entry" json:"entry"`
	DuplicateEntries []string `yaml:"duplicate_entries,omitempty" json:"duplicate_entries,omitempty"`
}

// IgnoreEntryProvenanceInfo is who added an ignore entry or deleted a column,
// when and why. AddedAt is RFC3339 in UTC.
type IgnoreEntryProvenanceInfo struct {
	Origin        string `yaml:"origin" json:"origin"`
	AddedAt       string `yaml:"added_at" json:"added_at"`
	AddedByUserID string `yaml:"added_by_user_id,omitempty" json:"added_by_user_id,omitempty"`
	Reason        string `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// DroppedColumnTotalsInfo is one column's totals over the files a
// dropped_column_data alert lists.
type DroppedColumnTotalsInfo struct {
	FieldName string `yaml:"field_name,omitempty" json:"field_name,omitempty"`
	Header    string `yaml:"header" json:"header"`
	Rows      int    `yaml:"rows" json:"rows"`
	Files     int    `yaml:"files" json:"files"`
}

// DroppedColumnFileInfo is one file that dropped data: the rows holding a
// value in each column it dropped, keyed as DroppedColumns is. At is RFC3339
// in UTC.
type DroppedColumnFileInfo struct {
	StoredItemID int            `yaml:"stored_item_id" json:"stored_item_id"`
	At           string         `yaml:"at" json:"at"`
	Columns      map[string]int `yaml:"columns" json:"columns"`
}

// DroppedColumnDecisionInfo is who made a decision on a dropped_column_data
// alert, and when (RFC3339 in UTC).
type DroppedColumnDecisionInfo struct {
	By string `yaml:"by" json:"by"`
	At string `yaml:"at" json:"at"`
}

// populateDroppedColumnBody copies the dropped_column_data fields of body
// into info and reports whether it set any of them.
func populateDroppedColumnBody(info *AlertBodyInfo, body *api.AlertBodySchema) bool {
	if s := body.Source; s != nil {
		info.Source = &DroppedColumnSourceInfo{Kind: string(s.Kind), OwnerID: s.OwnerID, Entry: s.Entry}
		if s.Scope != nil {
			info.Source.Scope = string(*s.Scope)
		}
		if s.DuplicateEntries != nil && len(*s.DuplicateEntries) > 0 {
			info.Source.DuplicateEntries = *s.DuplicateEntries
		}
	}
	info.Provenance = ignoreEntryProvenanceOf(body.Provenance)
	if body.DroppedColumns != nil && len(*body.DroppedColumns) > 0 {
		info.DroppedColumns = make(map[string]DroppedColumnTotalsInfo, len(*body.DroppedColumns))
		for key, c := range *body.DroppedColumns {
			totals := DroppedColumnTotalsInfo{Header: c.Header, Rows: c.Rows, Files: c.Files}
			if c.FieldName != nil {
				totals.FieldName = *c.FieldName
			}
			info.DroppedColumns[key] = totals
		}
	}
	if body.Files != nil && len(*body.Files) > 0 {
		info.Files = make([]DroppedColumnFileInfo, 0, len(*body.Files))
		for _, f := range *body.Files {
			at := f.At
			info.Files = append(info.Files, DroppedColumnFileInfo{
				StoredItemID: f.StoredItemID, At: formatTime(&at), Columns: f.Columns,
			})
		}
	}
	if body.FileCount != nil {
		n := *body.FileCount
		info.FileCount = &n
	}
	info.Acknowledged = droppedColumnDecision(body.Acknowledged)
	info.StoppedIgnoring = droppedColumnDecision(body.StoppedIgnoring)
	info.RestoreRequested = droppedColumnDecision(body.RestoreRequested)
	info.Unhidden = droppedColumnDecision(body.Unhidden)
	return hasDroppedColumnBody(info)
}

// hasDroppedColumnBody reports whether populateDroppedColumnBody set any field
// of info.
func hasDroppedColumnBody(info *AlertBodyInfo) bool {
	return info.Source != nil || info.Provenance != nil || info.DroppedColumns != nil || info.Files != nil ||
		info.FileCount != nil || info.Acknowledged != nil || info.StoppedIgnoring != nil ||
		info.RestoreRequested != nil || info.Unhidden != nil
}

// copyDroppedColumnBody copies the fields populateDroppedColumnBody sets from
// src to dst.
func copyDroppedColumnBody(dst, src *AlertBodyInfo) {
	dst.Source = src.Source
	dst.Provenance = src.Provenance
	dst.DroppedColumns = src.DroppedColumns
	dst.Files = src.Files
	dst.FileCount = src.FileCount
	dst.Acknowledged = src.Acknowledged
	dst.StoppedIgnoring = src.StoppedIgnoring
	dst.RestoreRequested = src.RestoreRequested
	dst.Unhidden = src.Unhidden
}

// ignoreEntryProvenanceOf converts p, nil when p is nil.
func ignoreEntryProvenanceOf(p *api.IgnoreEntryProvenanceSchema) *IgnoreEntryProvenanceInfo {
	if p == nil {
		return nil
	}
	at := p.AddedAt
	info := &IgnoreEntryProvenanceInfo{Origin: string(p.Origin), AddedAt: formatTime(&at)}
	if p.AddedByUserID != nil {
		info.AddedByUserID = p.AddedByUserID.String()
	}
	if p.Reason != nil {
		info.Reason = *p.Reason
	}
	return info
}

func droppedColumnDecision(d *api.DroppedColumnDecisionSchema) *DroppedColumnDecisionInfo {
	if d == nil {
		return nil
	}
	at := d.At
	return &DroppedColumnDecisionInfo{By: d.By.String(), At: formatTime(&at)}
}
