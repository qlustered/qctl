package datasets

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
)

func TestThirdPartySuccessSchemasMatchDataDecoders(t *testing.T) {
	for _, pair := range [][2]any{
		{api.GetDatasetsResponse{}, api.GetThirdPartyDatasetsResponse{}},
		{api.GetDataResponse{}, api.GetThirdPartyDataResponse{}},
		{api.PutDataForDownloadResponse{}, api.PutThirdPartyDataForDownloadResponse{}},
		{api.DeleteRowsInDatasetResponse{}, api.DeleteThirdPartyRowsInDatasetResponse{}},
		{api.DeleteAllBadRowsInDatasetViewResponse{}, api.DeleteAllThirdPartyBadRowsInDatasetViewResponse{}},
		{api.ReprocessBadRowsForDatasetViewResponse{}, api.ReprocessThirdPartyBadRowsForDatasetViewResponse{}},
		{api.ReprocessAllBadRowsForDatasetViewResponse{}, api.ReprocessAllThirdPartyBadRowsForDatasetViewResponse{}},
		{api.MoveRowsToQuarantineViewResponse{}, api.MoveThirdPartyRowsToQuarantineViewResponse{}},
		{api.MoveAllRowsToQuarantineViewResponse{}, api.MoveAllThirdPartyRowsToQuarantineViewResponse{}},
		{api.UpdateKeepInQuarantineViewResponse{}, api.UpdateThirdPartyKeepInQuarantineViewResponse{}},
		{api.GetQuarantineCountByStatusResponse{}, api.GetThirdPartyQuarantineCountByStatusResponse{}},
		{api.SearchAndReplaceResponse{}, api.SearchAndReplaceThirdPartyResponse{}},
		{api.ModifyCleanCellResponse{}, api.ModifyThirdPartyCleanCellResponse{}},
		{api.CheckColumnUniquenessResponse{}, api.CheckThirdPartyColumnUniquenessResponse{}},
		{api.DeleteRowsInDataSourceResponse{}, api.DeleteThirdPartyRowsInDataSourceResponse{}},
		{api.DeleteAllBadRowsForDataSourceViewResponse{}, api.DeleteAllThirdPartyBadRowsForDataSourceViewResponse{}},
		{api.ReprocessAllBadRowsForDataSourceViewResponse{}, api.ReprocessAllThirdPartyBadRowsForDataSourceViewResponse{}},
		{api.UpdateKeepInQuarantineForDataSourceViewResponse{}, api.UpdateThirdPartyKeepInQuarantineForDataSourceViewResponse{}},
		{api.DeleteRowsInStoredItemResponse{}, api.DeleteThirdPartyRowsInStoredItemResponse{}},
	} {
		first, third := reflect.TypeOf(pair[0]), reflect.TypeOf(pair[1])
		t.Run(third.Name(), func(t *testing.T) {
			firstBody, firstOK := first.FieldByName("JSON200")
			thirdBody, thirdOK := third.FieldByName("JSON200")
			if !firstOK || !thirdOK || firstBody.Type != thirdBody.Type {
				t.Fatalf("shared decoder for %s no longer matches %s", first.Name(), third.Name())
			}
		})
	}
}

// Every query parameter of a first-party data route reaches the wire unchanged
// on its third-party mirror: thirdPartyParams carries each one across.
func TestThirdPartyParamsCarryEveryQueryParameter(t *testing.T) {
	orgID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	t.Run("GetData", func(t *testing.T) {
		var params api.GetDataParams
		fillEveryField(t, reflect.ValueOf(&params).Elem())
		third, err := thirdPartyParams[api.GetThirdPartyDataParams](&params)
		if err != nil {
			t.Fatal(err)
		}
		assertSameFieldNames(t, params, *third)
		first, err := api.NewGetDataRequest("http://x", orgID, 1, &params)
		if err != nil {
			t.Fatal(err)
		}
		mirror, err := api.NewGetThirdPartyDataRequest("http://x", orgID, 1, third)
		assertSameQuery(t, first, mirror, err)
	})
	t.Run("PutDataForDownload", func(t *testing.T) {
		var params api.PutDataForDownloadParams
		fillEveryField(t, reflect.ValueOf(&params).Elem())
		third, err := thirdPartyParams[api.PutThirdPartyDataForDownloadParams](&params)
		if err != nil {
			t.Fatal(err)
		}
		assertSameFieldNames(t, params, *third)
		first, err := api.NewPutDataForDownloadRequest("http://x", orgID, 1, &params)
		if err != nil {
			t.Fatal(err)
		}
		mirror, err := api.NewPutThirdPartyDataForDownloadRequest("http://x", orgID, 1, third)
		assertSameQuery(t, first, mirror, err)
	})
}

func assertSameFieldNames(t *testing.T, first, third any) {
	t.Helper()
	names := func(v any) []string {
		typ := reflect.TypeOf(v)
		out := make([]string, typ.NumField())
		for i := range out {
			out[i] = typ.Field(i).Name
		}
		return out
	}
	if a, b := names(first), names(third); !slices.Equal(a, b) {
		t.Errorf("%T fields %v\n%T fields %v", first, a, third, b)
	}
}

func assertSameQuery(t *testing.T, first, mirror *http.Request, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if first.URL.RawQuery != mirror.URL.RawQuery {
		t.Errorf("third-party query differs\nfirst: %s\nthird: %s", first.URL.RawQuery, mirror.URL.RawQuery)
	}
}

// fillEveryField sets every field of the params struct v to a non-zero value.
func fillEveryField(t *testing.T, v reflect.Value) {
	t.Helper()
	for i := range v.NumField() {
		field := v.Field(i)
		if field.Kind() != reflect.Pointer {
			t.Fatalf("%s.%s is not a pointer; extend fillEveryField", v.Type().Name(), v.Type().Field(i).Name)
		}
		field.Set(reflect.New(field.Type().Elem()))
		fillValue(t, field.Elem())
	}
}

func fillValue(t *testing.T, v reflect.Value) {
	t.Helper()
	if u, ok := v.Addr().Interface().(json.Unmarshaler); ok {
		if err := u.UnmarshalJSON([]byte("42")); err != nil {
			t.Fatal(err)
		}
		return
	}
	switch v.Kind() {
	case reflect.Int:
		v.SetInt(42)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		v.SetString("x")
	case reflect.Array:
		fillValue(t, v.Index(v.Len()-1))
	case reflect.Uint8:
		v.SetUint(1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillValue(t, v.Index(0))
	default:
		t.Fatalf("fillValue: unhandled kind %s (%s)", v.Kind(), v.Type())
	}
}
