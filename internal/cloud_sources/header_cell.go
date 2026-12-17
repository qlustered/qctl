package cloud_sources

import (
	"fmt"
	"strings"

	"golang.org/x/text/cases"
)

// headerCellsKey is the spec and wire key of the header cell list.
const headerCellsKey = "header_cells"

// HeaderCell is one item of a CloudSource manifest's spec.header_cells: the
// cell above the data table whose text is Label, and the raw column its value
// fills on every row. It carries the json keys of api.HeaderCell.
type HeaderCell struct {
	Label  string `yaml:"label" json:"label"`
	Column string `yaml:"column" json:"column"`
}

// headerCellLabelKey returns label trimmed, its whitespace runs collapsed to
// one space, case-folded, and without one trailing ':', trimmed again.
func headerCellLabelKey(label string) string {
	folded := cases.Fold().String(strings.Join(strings.Fields(label), " "))
	return strings.TrimSpace(strings.TrimSuffix(folded, ":"))
}

// headerCellColumnKey returns column trimmed and case-folded.
func headerCellColumnKey(column string) string {
	return cases.Fold().String(strings.TrimSpace(column))
}

// validateHeaderCells refuses a blank label or column, two labels with one
// headerCellLabelKey, and two columns with one headerCellColumnKey. path names
// the list in each error's Field.
func validateHeaderCells(path string, cells []HeaderCell) []ValidationError {
	var errs []ValidationError
	labels := map[string]int{}
	columns := map[string]int{}
	for i, cell := range cells {
		at := fmt.Sprintf("%s[%d]", path, i)
		labelBlank := strings.TrimSpace(cell.Label) == ""
		columnBlank := strings.TrimSpace(cell.Column) == ""
		if labelBlank {
			errs = append(errs, ValidationError{Field: at + ".label", Message: "must not be blank"})
		}
		if columnBlank {
			errs = append(errs, ValidationError{Field: at + ".column", Message: "must not be blank"})
		}
		if !labelBlank {
			key := headerCellLabelKey(cell.Label)
			if first, seen := labels[key]; seen {
				errs = append(errs, ValidationError{
					Field: at + ".label",
					Message: fmt.Sprintf("%q repeats %s[%d].label %q; labels must differ once trimmed, whitespace runs collapsed, case folded and one trailing ':' dropped",
						cell.Label, path, first, cells[first].Label),
				})
			} else {
				labels[key] = i
			}
		}
		if !columnBlank {
			key := headerCellColumnKey(cell.Column)
			if first, seen := columns[key]; seen {
				errs = append(errs, ValidationError{
					Field: at + ".column",
					Message: fmt.Sprintf("%q repeats %s[%d].column %q; columns must differ once trimmed and case folded",
						cell.Column, path, first, cells[first].Column),
				})
			} else {
				columns[key] = i
			}
		}
	}
	return errs
}
