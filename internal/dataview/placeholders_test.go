package dataview

import (
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
)

func TestRender_PlaceholderRowsCount(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count *int
		want  string
	}{
		{"omitted", nil, "Matching Rows: 5 | Showing: 1\n"},
		{"zero", intPtr(0), "Matching Rows: 5 | Showing: 1\n"},
		{"counted", intPtr(3), "Matching Rows: 5 | Showing: 1 | Placeholder Rows: 3\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := reservedSchema(badReservedFields)
			s.TotalRows = 5
			s.PlaceholderRowsCount = tc.count
			out := render(t, mustNormalize(t, s, NormalizeOptions{RequestedPage: 1}), nil)
			if !strings.Contains(out, tc.want) {
				t.Errorf("summary does not contain %q:\n%s", tc.want, out)
			}
		})
	}
}

func TestRender_ScopePlaceholderRowsCount(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count *int
		want  string
	}{
		{"omitted", nil, "Bad Rows: 24\n"},
		{"zero", intPtr(0), "Bad Rows: 24\n"},
		{"counted", intPtr(4), "Bad Rows: 24 | Scope Placeholder Rows: 4\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := reservedSchema(badReservedFields)
			s.ScopePlaceholderRowsCount = tc.count
			out := render(t, mustNormalize(t, s, NormalizeOptions{RequestedPage: 1}), nil)
			if !strings.Contains(out, tc.want) {
				t.Errorf("summary does not contain %q:\n%s", tc.want, out)
			}
		})
	}
}

func TestNormalizeRejectsMisalignedPlaceholders(t *testing.T) {
	s := reservedSchema(badReservedFields)
	s.Placeholders = &[]*api.PlaceholderRowInfo{nil, {}}
	_, err := Normalize(s, NormalizeOptions{})
	if err == nil || !strings.Contains(err.Error(), "2 entries in placeholders for 1 result rows") {
		t.Fatalf("expected a placeholder alignment error, got %v", err)
	}
}
