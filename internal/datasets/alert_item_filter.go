package datasets

import (
	"context"
	"net/http"
	"strconv"

	"github.com/qlustered/qctl/internal/api"
)

// alertItemIDParam is the get_data query parameter this file exists to send.
const alertItemIDParam = "alert_item_id"

// DataQueryOption is a get_data query parameter sent by a request editor
// rather than through the generated params struct.
type DataQueryOption func(*dataQuery)

type dataQuery struct {
	alertItemID *int
}

// WithAlertItemID filters the rows to those held by one alert.
//
// It sets alert_item_id on the request URL through a request editor, not
// through api.GetDataParams.AlertItemID. The int is deliberate: the
// backend coerces the parameter with int() and answers 400 for anything else,
// treating only the literal "null" as "no filter" — a browser-URL artifact,
// not a second identifier space (atlas capi/capi/views/data_view_core.py,
// get_data_core).
//
// The caller is responsible for also sending is_bad_data: the filter is
// applied under `if alert_item_id is not None and is_bad_data`, and
// alert_item_id is absent from get_data_core's bad-data-only 400 list, so a
// clean-rows request returns the whole unfiltered page at HTTP 200.
func WithAlertItemID(id int) DataQueryOption {
	return func(q *dataQuery) { q.alertItemID = &id }
}

// editors turns the collected options into request editors for the generated
// client. Returns nil when nothing was set, so the ordinary request is built
// and sent exactly as before.
func (q dataQuery) editors() []api.RequestEditorFn {
	var out []api.RequestEditorFn
	if q.alertItemID != nil {
		id := *q.alertItemID
		out = append(out, func(_ context.Context, req *http.Request) error {
			values := req.URL.Query()
			values.Set(alertItemIDParam, strconv.Itoa(id))
			req.URL.RawQuery = values.Encode()
			return nil
		})
	}
	return out
}

// applyDataQueryOptions collapses the variadic options into request editors.
func applyDataQueryOptions(opts []DataQueryOption) []api.RequestEditorFn {
	var q dataQuery
	for _, opt := range opts {
		opt(&q)
	}
	return q.editors()
}
