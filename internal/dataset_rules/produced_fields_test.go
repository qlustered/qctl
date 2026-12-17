package dataset_rules //nolint:revive // Public package name matches the established resource domain.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/row_filters"
	"github.com/qlustered/qctl/internal/rule_versions"
	"github.com/qlustered/qctl/internal/testutil"
)

// enrichingRevision is a rule that reads full_name and writes two new columns,
// declaring a schema for one of them and none for the other -- the split that
// separates "qctl fills field_schema in" from "qctl asks for it".
func enrichingRevision() *rule_versions.RuleRevisionFull {
	schemas := map[string]map[string]interface{}{
		"first_name": {"type": "String", "args": []interface{}{64}, "is_nullable": true},
	}
	return &rule_versions.RuleRevisionFull{
		ID:                   uuid.MustParse("aaaa0000-bbbb-cccc-dddd-eeeeeeee0001"),
		Release:              "1.0.0",
		InputColumns:         []string{"full_name"},
		EnrichesColumns:      []string{"first_name", "last_name"},
		CorrectsColumns:      []string{"full_name_fixed"},
		EnrichedFieldSchemas: &schemas,
	}
}

// producedManifest is an instantiate manifest declaring the given entries.
func producedManifest(entries []ProducedFieldEntry) *TableRuleApplyManifest {
	m := &TableRuleApplyManifest{APIVersion: "qluster.ai/v1", Kind: "TableRule"}
	m.Spec.DatasetID = 1
	m.Spec.RuleRevisionID = "aaaa0000-bbbb-cccc-dddd-eeeeeeee0001"
	m.Spec.ProducedFields = &entries
	return m
}

// assertBadUsage fails unless err is a client-side validation failure (exit 2)
// naming want. The exit code is asserted rather than the message alone,
// because a bare fmt.Errorf in a new validator degrades to exit 1 while still
// reading perfectly.
func assertBadUsage(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error mentioning %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to contain %q", err.Error(), want)
	}
	if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want %d", got, qerrors.ExitBadUsage)
	}
}

func TestResolveProducedFields_FillsFieldSchemaFromTheRevision(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{RuleFieldName: "first_name", DatasetFieldName: "customer_first"}})

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("expected the revision's declaration to be taken, got: %v", err)
	}
	got := (*m.Spec.ProducedFields)[0].FieldSchema
	if got["type"] != "String" {
		t.Errorf("field_schema = %v, want the revision's String declaration", got)
	}
}

// The filled schema must be a copy: mutating it later (or resolving a second
// manifest) must not write through to the fetched revision.
func TestResolveProducedFields_DoesNotAliasTheRevisionsMap(t *testing.T) {
	rev := enrichingRevision()
	m := producedManifest([]ProducedFieldEntry{{RuleFieldName: "first_name", DatasetFieldName: "customer_first"}})
	if err := ResolveProducedFields(m, rev, "f.yaml"); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	(*m.Spec.ProducedFields)[0].FieldSchema["type"] = "Text"

	if (*rev.EnrichedFieldSchemas)["first_name"]["type"] != "String" {
		t.Error("resolving wrote through to the rule revision's own schema map")
	}
}

// generated_by is server-stamped and ignored on the way in, so a revision that
// carries one must not seed it back into the request.
func TestResolveProducedFields_DropsGeneratedByFromTheDefault(t *testing.T) {
	rev := enrichingRevision()
	(*rev.EnrichedFieldSchemas)["first_name"]["generated_by"] = testutil.RuleOutputStamp(
		"550e8400-e29b-41d4-a716-446655440000", rev.ID.String(), "first_name")
	m := producedManifest([]ProducedFieldEntry{{RuleFieldName: "first_name", DatasetFieldName: "customer_first"}})

	if err := ResolveProducedFields(m, rev, "f.yaml"); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if _, ok := (*m.Spec.ProducedFields)[0].FieldSchema["generated_by"]; ok {
		t.Error("generated_by survived into the request's field_schema")
	}
}

// A manifest can restate the stamp -- copied out of `describe table-rule -vv`,
// say. The server would overwrite it, but qctl does not lean on that: the
// stamp is dropped and the rest of the stated definition is kept.
func TestResolveProducedFields_DropsAGeneratedByTheManifestStates(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema: map[string]interface{}{
			"type": "Text",
			"generated_by": testutil.RuleOutputStamp(
				"550e8400-e29b-41d4-a716-446655440000", "aaaa0000-bbbb-cccc-dddd-eeeeeeee0001", "first_name"),
		},
	}})

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	got := (*m.Spec.ProducedFields)[0].FieldSchema
	if _, ok := got["generated_by"]; ok {
		t.Errorf("generated_by survived into the request's field_schema: %v", got)
	}
	if got["type"] != "Text" {
		t.Errorf("field_schema = %v, want the stated Text kept", got)
	}
}

// A field_schema holding nothing but the stamp states no definition, so it is
// filled from the revision exactly as an omitted one is.
func TestResolveProducedFields_AGeneratedByAloneIsAnOmittedFieldSchema(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema: map[string]interface{}{
			"generated_by": testutil.RuleOutputStamp(
				"550e8400-e29b-41d4-a716-446655440000", "aaaa0000-bbbb-cccc-dddd-eeeeeeee0001", "first_name"),
		},
	}})

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("expected the revision's declaration to be taken, got: %v", err)
	}
	got := (*m.Spec.ProducedFields)[0].FieldSchema
	if _, ok := got["generated_by"]; ok {
		t.Errorf("generated_by survived into the request's field_schema: %v", got)
	}
	if got["type"] != "String" {
		t.Errorf("field_schema = %v, want the revision's String declaration", got)
	}
}

func TestResolveProducedFields_KeepsAnExplicitFieldSchema(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": "Text"},
	}})

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if got := (*m.Spec.ProducedFields)[0].FieldSchema["type"]; got != "Text" {
		t.Errorf("field_schema.type = %v, want the manifest's own Text", got)
	}
}

func TestResolveProducedFields_NoDeclaredSchemaIsRejected(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{RuleFieldName: "last_name", DatasetFieldName: "customer_last"}})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "field_schema is required")
}

func TestResolveProducedFields_CorrectsColumnIsAnAllowedOutput(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "full_name_fixed",
		DatasetFieldName: "full_name_clean",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("a corrects_columns field must be produceable, got: %v", err)
	}
}

func TestResolveProducedFields_UnknownRuleFieldNamesTheAllowedSet(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "middle_name",
		DatasetFieldName: "customer_middle",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "allowed: [first_name, full_name_fixed, last_name]")
}

// An input column is not an output: mapping it is how you bind an existing
// column, and producing it would claim the rule creates what it reads.
func TestResolveProducedFields_InputColumnIsNotAnOutput(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "full_name",
		DatasetFieldName: "customer_name",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "is not one of the rule revision's output fields")
}

// The wildcard names no single column, so it can never be produced -- and the
// error must not offer it as an option.
func TestResolveProducedFields_WildcardIsNeverAllowed(t *testing.T) {
	rev := enrichingRevision()
	rev.EnrichesColumns = []string{"*"}
	rev.CorrectsColumns = nil
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "*",
		DatasetFieldName: "anything",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})

	err := ResolveProducedFields(m, rev, "f.yaml")
	assertBadUsage(t, err, "writes no columns")
}

func TestResolveProducedFields_ValidatesColumnIsNotAnOutput(t *testing.T) {
	rev := enrichingRevision()
	rev.ValidatesColumns = []string{"checked"}
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "checked",
		DatasetFieldName: "checked_col",
		FieldSchema:      map[string]interface{}{"type": "Boolean"},
	}})

	err := ResolveProducedFields(m, rev, "f.yaml")
	assertBadUsage(t, err, "is not one of the rule revision's output fields")
}

func TestResolveProducedFields_DuplicateRuleFieldRejected(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "a", FieldSchema: map[string]interface{}{"type": "String"}},
		{RuleFieldName: "first_name", DatasetFieldName: "b", FieldSchema: map[string]interface{}{"type": "String"}},
	})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, `rule_field_name "first_name" twice`)
}

func TestResolveProducedFields_DuplicateDatasetFieldRejected(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "same", FieldSchema: map[string]interface{}{"type": "String"}},
		{RuleFieldName: "last_name", DatasetFieldName: "same", FieldSchema: map[string]interface{}{"type": "String"}},
	})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, `dataset_field_name "same" twice`)
}

func TestResolveProducedFields_BlankNamesRejected(t *testing.T) {
	cases := []struct {
		name  string
		entry ProducedFieldEntry
		want  string
	}{
		{"no rule field", ProducedFieldEntry{DatasetFieldName: "x"}, "rule_field_name is required"},
		{"no dataset field", ProducedFieldEntry{RuleFieldName: "first_name"}, "dataset_field_name is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ResolveProducedFields(producedManifest([]ProducedFieldEntry{tc.entry}), enrichingRevision(), "f.yaml")
			assertBadUsage(t, err, tc.want)
		})
	}
}

func TestResolveProducedFields_UnknownFieldTypeRejected(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": "Stringg"},
	}})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, `"Stringg" is not a column type`)
}

// A revision that declares a schema with no type cannot supply a default that
// the server would accept, so the local check has to fire on it too.
func TestResolveProducedFields_DefaultWithoutATypeIsRejected(t *testing.T) {
	rev := enrichingRevision()
	(*rev.EnrichedFieldSchemas)["last_name"] = map[string]interface{}{"is_nullable": true}
	m := producedManifest([]ProducedFieldEntry{{RuleFieldName: "last_name", DatasetFieldName: "customer_last"}})

	err := ResolveProducedFields(m, rev, "f.yaml")
	assertBadUsage(t, err, "field_schema.type is required")
}

func TestResolveProducedFields_NonStringTypeRejected(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": 7},
	}})

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "field_schema.type must be a string")
}

// A fresh instantiate cannot bind a column it is about to create.
func TestResolveProducedFields_InstantiateRefusesAnyMappingEntry(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})
	m.Spec.ColumnMapping = map[string]string{"first_name": "customer_first"}

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "spec.column_mapping must not bind")
}

func TestResolveProducedFields_UpgradeAllowsMatchingPredecessorMapping(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})
	m.Spec.UpgradedFrom = "550e8400-e29b-41d4-a716-446655440000"
	m.Spec.ColumnMapping = map[string]string{"first_name": "customer_first"}
	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("matching upgrade output rejected: %v", err)
	}
	m.Spec.ColumnMapping["first_name"] = "other_column"
	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "drop one of the two")
}

// On patch the same key is what a round-tripped manifest carries: the server
// auto-extends the live mapping with each produced binding, so restating it is
// normal and only a contradiction is an error.
func TestResolveProducedFields_PatchAllowsAnAgreeingMappingEntry(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})
	m.Metadata.ID = "550e8400-e29b-41d4-a716-446655440000"
	m.Spec.ColumnMapping = map[string]string{"first_name": "customer_first"}

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("an agreeing mapping entry must be accepted on patch, got: %v", err)
	}
}

func TestResolveProducedFields_PatchRejectsADisagreeingMappingEntry(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{{
		RuleFieldName:    "first_name",
		DatasetFieldName: "customer_first",
		FieldSchema:      map[string]interface{}{"type": "String"},
	}})
	m.Metadata.ID = "550e8400-e29b-41d4-a716-446655440000"
	m.Spec.ColumnMapping = map[string]string{"first_name": "somewhere_else"}

	err := ResolveProducedFields(m, enrichingRevision(), "f.yaml")
	assertBadUsage(t, err, "drop one of the two")
}

// Sorting is what makes the patch body and the diff stable: the manifest's
// order is the author's, and comparing it against a sorted live set would
// report a change on a reordered file.
func TestResolveProducedFields_SortsByRuleFieldName(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{
		{RuleFieldName: "last_name", DatasetFieldName: "b", FieldSchema: map[string]interface{}{"type": "String"}},
		{RuleFieldName: "first_name", DatasetFieldName: "a", FieldSchema: map[string]interface{}{"type": "String"}},
	})

	if err := ResolveProducedFields(m, enrichingRevision(), "f.yaml"); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if got := (*m.Spec.ProducedFields)[0].RuleFieldName; got != "first_name" {
		t.Errorf("first entry = %q, want first_name", got)
	}
}

// A manifest that says nothing about produced fields must never need a rule
// revision -- passing nil is how the caller says it fetched none.
func TestResolveProducedFields_AbsentNeedsNoRevision(t *testing.T) {
	m := &TableRuleApplyManifest{}
	if err := ResolveProducedFields(m, nil, "f.yaml"); err != nil {
		t.Errorf("an absent spec.produced_fields must resolve to nothing, got: %v", err)
	}
}

// The clear is an instruction about declarations that already exist; it names
// no rule field, so it needs no revision either.
func TestResolveProducedFields_ClearNeedsNoRevision(t *testing.T) {
	m := producedManifest([]ProducedFieldEntry{})
	if err := ResolveProducedFields(m, nil, "f.yaml"); err != nil {
		t.Errorf("`produced_fields: []` must resolve to nothing, got: %v", err)
	}
}

func TestNeedsRuleRevision(t *testing.T) {
	empty := []ProducedFieldEntry{}
	declared := []ProducedFieldEntry{{RuleFieldName: "first_name", DatasetFieldName: "customer_first"}}
	params := map[string]interface{}{"threshold": 1}
	cases := []struct {
		name string
		set  func(m *TableRuleApplyManifest)
		want bool
	}{
		{"nothing", func(*TableRuleApplyManifest) {}, false},
		{"a rename", func(m *TableRuleApplyManifest) { n := "x"; m.Spec.InstanceName = &n }, false},
		{"params", func(m *TableRuleApplyManifest) { m.Spec.Params = &params }, true},
		{"produced fields", func(m *TableRuleApplyManifest) { m.Spec.ProducedFields = &declared }, true},
		// A clear of a rule that declares nothing restates it.
		{"the produced-field clear of nothing", func(m *TableRuleApplyManifest) { m.Spec.ProducedFields = &empty }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &TableRuleApplyManifest{}
			tc.set(m)
			if got := NeedsRuleRevision(m, liveDetail()); got != tc.want {
				t.Errorf("NeedsRuleRevision = %v, want %v", got, tc.want)
			}
		})
	}
}

// A clear of a rule that declares something drops its outputs, and what that
// does to the rule depends on the revision.
func TestNeedsRuleRevision_ClearOfLiveDeclarations(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{})
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))
	if !NeedsRuleRevision(m, live) {
		t.Error("NeedsRuleRevision = false, want true for a clear of a live declaration")
	}
}

func TestPatchRevisionID_PrefersTheRebindTarget(t *testing.T) {
	detail := &DatasetRuleDetail{RuleRevision: api.RuleRevisionSmallSchema{ID: uuid.MustParse("11111111-1111-1111-1111-111111111111")}}
	m := &TableRuleApplyManifest{}

	if got := PatchRevisionID(m, detail); got != "11111111-1111-1111-1111-111111111111" {
		t.Errorf("without a rebind the live revision governs, got %q", got)
	}
	m.Spec.RuleRevisionID = "22222222-2222-2222-2222-222222222222"
	if got := PatchRevisionID(m, detail); got != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("with a rebind the target governs, got %q", got)
	}
}

func TestProducedFieldsFromResponse_DropsServerOwnedKeysAndSorts(t *testing.T) {
	fields := []api.ProducedFieldResponseSchema{
		{
			ID:               uuid.MustParse("33333333-3333-3333-3333-333333333333"),
			RuleFieldName:    "last_name",
			DatasetFieldName: "customer_last",
			FieldSchema: map[string]interface{}{
				"type":         "String",
				"generated_by": map[string]interface{}{"type": "rule_output"},
			},
		},
		{
			ID:               uuid.MustParse("44444444-4444-4444-4444-444444444444"),
			RuleFieldName:    "first_name",
			DatasetFieldName: "customer_first",
			FieldSchema:      map[string]interface{}{"type": "String"},
		},
	}

	got, err := json.Marshal(ProducedFieldsFromResponse(&fields))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `[{"rule_field_name":"first_name","dataset_field_name":"customer_first","field_schema":{"type":"String"}},` +
		`{"rule_field_name":"last_name","dataset_field_name":"customer_last","field_schema":{"type":"String"}}]`
	if string(got) != want {
		t.Errorf("round-trip shape =\n%s\nwant\n%s", got, want)
	}
}

// A rule with no produced fields renders as `[]`, not `null`: the live side of
// the diff is compared against a manifest's `produced_fields: []`, and a null
// would report clearing nothing as a change.
func TestProducedFieldsFromResponse_EmptyIsNotNull(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields *[]api.ProducedFieldResponseSchema
	}{
		{"absent", nil},
		{"empty", &[]api.ProducedFieldResponseSchema{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(ProducedFieldsFromResponse(tc.fields))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != "[]" {
				t.Errorf("rendered %s, want []", got)
			}
		})
	}
}

func TestFormatProducedFields(t *testing.T) {
	if got := FormatProducedFields(nil); got != "(none)" {
		t.Errorf("no declarations = %q, want (none)", got)
	}
	entries := []ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
		{RuleFieldName: "last_name", DatasetFieldName: "customer_last"},
	}
	want := "first_name -> customer_first (String), last_name -> customer_last"
	if got := FormatProducedFields(entries); got != want {
		t.Errorf("FormatProducedFields = %q, want %q", got, want)
	}
}

// liveDetail is a rule whose server-side declarations are the given entries.
// The response shape carries the server-owned keys a real answer carries --
// ids and timestamps -- because the reconcile has to see past them.
func liveDetail(entries ...api.ProducedFieldResponseSchema) *DatasetRuleDetail {
	d := &DatasetRuleDetail{}
	if entries != nil {
		d.ProducedFields = &entries
	}
	return d
}

func liveField(ruleField, datasetField string, schema map[string]interface{}) api.ProducedFieldResponseSchema {
	return api.ProducedFieldResponseSchema{
		ID:               uuid.MustParse("dddd0000-bbbb-cccc-dddd-eeeeeeee0001"),
		RuleFieldName:    ruleField,
		DatasetFieldName: datasetField,
		FieldSchema:      schema,
	}
}

// patchManifest is a patch manifest (metadata.id set) declaring the given
// entries, which is the only mode the reconcile runs in.
func patchManifest(entries *[]ProducedFieldEntry) *TableRuleApplyManifest {
	m := &TableRuleApplyManifest{APIVersion: "qluster.ai/v1", Kind: "TableRule"}
	m.Metadata.ID = "cccc0000-bbbb-cccc-dddd-eeeeeeee0001"
	m.Spec.DatasetID = 1
	m.Spec.ProducedFields = entries
	return m
}

// enabledSplitRule is an enabled rule of enrichingRevision that produces
// first_name and last_name, with the bindings the server adds for them.
func enabledSplitRule() *DatasetRuleDetail {
	live := liveDetail(
		liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}),
		liveField("last_name", "customer_last", map[string]interface{}{"type": "String"}),
	)
	live.State = api.DatasetRuleStateEnabled
	live.DatasetID = 1
	live.ColumnMappingDict = map[string]string{"full_name": "name", "first_name": "customer_first", "last_name": "customer_last"}
	return live
}

// keepFirstName declares first_name as enabledSplitRule does, dropping last_name.
func keepFirstName() *[]ProducedFieldEntry {
	return &[]ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
	}
}

// reconcile runs ReconcileProducedFieldsWithLive against an applied schema
// holding every column live declares, none deleted, and fails the test on an
// error.
func reconcile(t *testing.T, m *TableRuleApplyManifest, live *DatasetRuleDetail, rev *rule_versions.RuleRevisionFull) *ProducedFieldEffects {
	t.Helper()
	applied := AppliedColumns{}
	for _, entry := range ProducedFieldsFromResponse(live.ProducedFields) {
		applied[entry.DatasetFieldName] = false
	}
	return reconcileWith(t, m, live, rev, applied)
}

// reconcileWith runs ReconcileProducedFieldsWithLive against applied and
// fails the test on an error.
func reconcileWith(t *testing.T, m *TableRuleApplyManifest, live *DatasetRuleDetail, rev *rule_versions.RuleRevisionFull, applied AppliedColumns) *ProducedFieldEffects {
	t.Helper()
	effects, err := ReconcileProducedFieldsWithLive(m, live, rev, func() (AppliedColumns, error) { return applied, nil }, "f.yaml")
	if err != nil {
		t.Fatalf("ReconcileProducedFieldsWithLive: %v", err)
	}
	return effects
}

// assertSent fails unless the manifest still carries want as its
// spec.produced_fields, which is what BuildPatchMap sends.
func assertSent(t *testing.T, m *TableRuleApplyManifest, want []ProducedFieldEntry) {
	t.Helper()
	if m.Spec.ProducedFields == nil {
		t.Fatal("spec.produced_fields was dropped, want it sent")
	}
	got, _ := json.Marshal(*m.Spec.ProducedFields)
	wantJSON, _ := json.Marshal(want)
	if string(got) != string(wantJSON) {
		t.Errorf("spec.produced_fields = %s, want %s", got, wantJSON)
	}
}

// A manifest that says nothing about produced fields is not an instruction
// about them, so the reconcile leaves the absent key absent.
func TestReconcileProducedFields_AbsentIsLeftAlone(t *testing.T) {
	m := patchManifest(nil)
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))

	if effects := reconcile(t, m, live, nil); effects != nil {
		t.Errorf("effects = %+v, want nil", effects)
	}
	if m.Spec.ProducedFields != nil {
		t.Errorf("spec.produced_fields = %+v, want it left absent", *m.Spec.ProducedFields)
	}
}

// The restatement `get table-rule -o yaml | apply -f` sends is dropped from the
// body: forwarding it would re-merge into the table's draft migration and open
// one when none exists, with no review alert, which is a side effect for a
// request the user reads as a no-op.
func TestReconcileProducedFields_ExactRestatementIsDropped(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
	})
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))

	if effects := reconcile(t, m, live, nil); effects != nil {
		t.Errorf("effects = %+v, want nil", effects)
	}
	if m.Spec.ProducedFields != nil {
		t.Errorf("spec.produced_fields = %+v, want the key dropped from the body", *m.Spec.ProducedFields)
	}
}

// The server stamps a generated_by block into field_schema that no manifest
// carries, so comparing the raw schemas would read every round-trip as a
// retype. Round-tripping through `get -o yaml` is the documented way to edit a
// rule, so this is the common case rather than a corner.
func TestReconcileProducedFields_ServerStampedGeneratedByIsNotARetype(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
	})
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{
		"type":         "String",
		"generated_by": map[string]interface{}{"rule_field_name": "first_name"},
	}))

	if effects := reconcile(t, m, live, nil); effects != nil {
		t.Errorf("effects = %+v, want nil: only generated_by differs", effects)
	}
	if m.Spec.ProducedFields != nil {
		t.Errorf("spec.produced_fields = %+v, want the key dropped: only generated_by differs", *m.Spec.ProducedFields)
	}
}

// Declaring a column the rule does not write yet is sent exactly as written,
// and touches no live declaration.
func TestReconcileProducedFields_AddIsSentUnchanged(t *testing.T) {
	declared := []ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
		{RuleFieldName: "last_name", DatasetFieldName: "customer_last", FieldSchema: map[string]interface{}{"type": "String"}},
	}
	m := patchManifest(&declared)
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))

	if effects := reconcile(t, m, live, enrichingRevision()); effects != nil {
		t.Errorf("effects = %+v, want nil for a pure add", effects)
	}
	assertSent(t, m, declared)
}

// Pointing an output field at another column soft-deletes the column it wrote,
// and leaves the field declared, so the rule binds the new column and keeps
// running.
func TestReconcileProducedFields_RenameOntoAnotherColumnSoftDeletesTheOldOne(t *testing.T) {
	declared := []ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "given_name", FieldSchema: map[string]interface{}{"type": "String"}},
	}
	m := patchManifest(&declared)
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))
	live.ColumnMappingDict = map[string]string{"first_name": "customer_first"}

	effects := reconcile(t, m, live, enrichingRevision())
	assertSent(t, m, declared)
	if effects == nil || !slices.Equal(effects.SoftDeleted, []string{"customer_first"}) {
		t.Fatalf("effects = %+v, want customer_first soft-deleted", effects)
	}
	if len(effects.Disabling)+len(effects.Refusing) != 0 {
		t.Errorf("effects = %+v, want no rule consequence: first_name is still declared", effects)
	}
}

// Dropping an enrichment output the revision neither reads nor corrects is
// sent; the candidate's mapping keeps binding it to its column, so the
// promotion leaves the rule disabled.
func TestReconcileProducedFields_DropOfAnEnrichmentOutputDisablesTheRule(t *testing.T) {
	m := patchManifest(keepFirstName())

	effects := reconcile(t, m, enabledSplitRule(), enrichingRevision())
	assertSent(t, m, *keepFirstName())
	if effects == nil {
		t.Fatal("effects = nil, want the drop described")
	}
	if !slices.Equal(effects.SoftDeleted, []string{"customer_last"}) {
		t.Errorf("SoftDeleted = %v, want [customer_last]", effects.SoftDeleted)
	}
	if !slices.Equal(effects.Disabling, []string{"last_name"}) || len(effects.Refusing) != 0 {
		t.Errorf("Disabling = %v, Refusing = %v, want last_name disabling only", effects.Disabling, effects.Refusing)
	}
	if effects.Paused || !effects.LiveReadsHidden || effects.DatasetID != 1 {
		t.Errorf("effects = %+v, want an enabled rule of table 1 whose live mapping reads the hidden column", effects)
	}
}

// `produced_fields: []` against a rule that declares something is the same
// drop, written the shortest way.
func TestReconcileProducedFields_ClearOfALiveDeclarationIsSent(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{})

	effects := reconcile(t, m, enabledSplitRule(), enrichingRevision())
	assertSent(t, m, []ProducedFieldEntry{})
	if effects == nil || !slices.Equal(effects.SoftDeleted, []string{"customer_first", "customer_last"}) {
		t.Fatalf("effects = %+v, want both columns soft-deleted", effects)
	}
	if !slices.Equal(effects.Disabling, []string{"first_name", "last_name"}) {
		t.Errorf("Disabling = %v, want [first_name last_name]", effects.Disabling)
	}
}

// A dropped output the revision corrects -- and so reads -- is still bound to
// the soft-deleted column, which refuses the promotion.
func TestReconcileProducedFields_DropOfACorrectedOutputRefusesThePromotion(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{})
	live := liveDetail(liveField("full_name_fixed", "name_fixed", map[string]interface{}{"type": "String"}))
	live.State = api.DatasetRuleStateEnabled
	live.ColumnMappingDict = map[string]string{"full_name": "name", "full_name_fixed": "name_fixed"}

	effects := reconcile(t, m, live, enrichingRevision())
	if effects == nil || !slices.Equal(effects.Refusing, []string{"full_name_fixed"}) || len(effects.Disabling) != 0 {
		t.Errorf("effects = %+v, want full_name_fixed refusing", effects)
	}
}

// An enrichment output the revision also validates is read, so dropping it
// refuses the promotion rather than disabling the rule.
func TestReconcileProducedFields_DropOfAValidatedEnrichmentOutputRefusesThePromotion(t *testing.T) {
	rev := enrichingRevision()
	rev.ValidatesColumns = []string{"last_name"}
	m := patchManifest(keepFirstName())

	effects := reconcile(t, m, enabledSplitRule(), rev)
	if effects == nil || !slices.Equal(effects.Refusing, []string{"last_name"}) || len(effects.Disabling) != 0 {
		t.Errorf("effects = %+v, want last_name refusing", effects)
	}
}

// A manifest whose column_mapping binds the dropped output to another column
// leaves the soft-deleted column unbound, so the rule has no consequence.
func TestReconcileProducedFields_DropRemappedElsewhereHasNoRuleConsequence(t *testing.T) {
	m := patchManifest(keepFirstName())
	m.Spec.ColumnMapping = map[string]string{"full_name": "name", "first_name": "customer_first", "last_name": "surname"}

	effects := reconcile(t, m, enabledSplitRule(), enrichingRevision())
	if effects == nil || !slices.Equal(effects.SoftDeleted, []string{"customer_last"}) {
		t.Fatalf("effects = %+v, want customer_last soft-deleted", effects)
	}
	if len(effects.Disabling)+len(effects.Refusing) != 0 {
		t.Errorf("effects = %+v, want no rule consequence", effects)
	}
}

// A rebind target that no longer names the dropped output loses its binding,
// so the rule has no consequence either.
func TestReconcileProducedFields_DropTheGoverningRevisionDoesNotNameHasNoRuleConsequence(t *testing.T) {
	rev := enrichingRevision()
	rev.EnrichesColumns = []string{"first_name"}
	m := patchManifest(keepFirstName())

	effects := reconcile(t, m, enabledSplitRule(), rev)
	if effects == nil || len(effects.Disabling)+len(effects.Refusing) != 0 {
		t.Errorf("effects = %+v, want customer_last soft-deleted with no rule consequence", effects)
	}
}

// A drop judged without the revision it needs is a programming error, not a
// verdict on the manifest.
func TestReconcileProducedFields_DropWithoutARevisionIsAnInternalError(t *testing.T) {
	applied := func() (AppliedColumns, error) { return AppliedColumns{"customer_last": false}, nil }
	_, err := ReconcileProducedFieldsWithLive(patchManifest(keepFirstName()), enabledSplitRule(), nil, applied, "f.yaml")
	if err == nil {
		t.Fatal("expected an internal error")
	}
	if got := qerrors.GetExitCode(err); got == qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want anything but bad usage", got)
	}
}

// `produced_fields: []` against a rule that declares nothing changes nothing,
// so it is dropped.
func TestReconcileProducedFields_ClearOfNothingIsDropped(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{})

	if effects := reconcile(t, m, liveDetail(), nil); effects != nil {
		t.Errorf("effects = %+v, want nil", effects)
	}
	if m.Spec.ProducedFields != nil {
		t.Errorf("spec.produced_fields = %+v, want the key dropped from the body", *m.Spec.ProducedFields)
	}
}

// Retyping a column the rule already writes is sent and hides nothing.
func TestReconcileProducedFields_RetypeIsSent(t *testing.T) {
	declared := []ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "Integer"}},
		{RuleFieldName: "last_name", DatasetFieldName: "customer_last", FieldSchema: map[string]interface{}{"type": "String"}},
	}
	m := patchManifest(&declared)

	effects := reconcile(t, m, enabledSplitRule(), enrichingRevision())
	assertSent(t, m, declared)
	if effects == nil || !slices.Equal(effects.Retyped, []string{"customer_first"}) {
		t.Fatalf("effects = %+v, want customer_first retyped", effects)
	}
	if len(effects.SoftDeleted)+len(effects.Disabling)+len(effects.Refusing) != 0 {
		t.Errorf("effects = %+v, want a retype to hide nothing", effects)
	}
}

// A paused rule's patch takes the direct path, so a drop, a clear and a retype
// are all sent, with the columns they touch and no candidate consequence.
func TestReconcileProducedFields_PausedRuleSendsReplacementUnchanged(t *testing.T) {
	tests := []struct {
		name     string
		declared []ProducedFieldEntry
		live     []api.ProducedFieldResponseSchema
	}{
		{
			name: "drop",
			declared: []ProducedFieldEntry{
				{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
			},
			live: []api.ProducedFieldResponseSchema{
				liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}),
				liveField("last_name", "customer_last", map[string]interface{}{"type": "String"}),
			},
		},
		{
			name:     "clear",
			declared: []ProducedFieldEntry{},
			live: []api.ProducedFieldResponseSchema{
				liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}),
			},
		},
		{
			name: "retype",
			declared: []ProducedFieldEntry{
				{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "Integer"}},
			},
			live: []api.ProducedFieldResponseSchema{
				liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := patchManifest(&tc.declared)
			live := liveDetail(tc.live...)
			live.State = api.DatasetRuleStateDisabled
			live.ColumnMappingDict = map[string]string{"first_name": "customer_first", "last_name": "customer_last"}

			effects := reconcile(t, m, live, enrichingRevision())
			assertSent(t, m, tc.declared)
			if effects == nil || !effects.Paused {
				t.Fatalf("effects = %+v, want a paused rule's effects", effects)
			}
			if len(effects.Disabling)+len(effects.Refusing) != 0 {
				t.Errorf("effects = %+v, want no candidate consequence on the direct path", effects)
			}
		})
	}
}

// A retype riding along with an add is sent and reported.
func TestReconcileProducedFields_RetypeRidingWithAnAddIsSent(t *testing.T) {
	declared := []ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "Integer"}},
		{RuleFieldName: "last_name", DatasetFieldName: "customer_last", FieldSchema: map[string]interface{}{"type": "String"}},
	}
	m := patchManifest(&declared)
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))

	effects := reconcile(t, m, live, enrichingRevision())
	assertSent(t, m, declared)
	if effects == nil || !slices.Equal(effects.Retyped, []string{"customer_first"}) {
		t.Errorf("effects = %+v, want customer_first retyped", effects)
	}
}

// A drop and a retype in one manifest are reported together.
func TestReconcileProducedFields_DropAndRetypeAreReportedTogether(t *testing.T) {
	declared := []ProducedFieldEntry{
		{RuleFieldName: "first_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "Integer"}},
	}
	m := patchManifest(&declared)

	effects := reconcile(t, m, enabledSplitRule(), enrichingRevision())
	assertSent(t, m, declared)
	if effects == nil || !slices.Equal(effects.SoftDeleted, []string{"customer_last"}) || !slices.Equal(effects.Retyped, []string{"customer_first"}) {
		t.Errorf("effects = %+v, want customer_last soft-deleted and customer_first retyped", effects)
	}
}

// A column the rule declares that the applied schema lacks still sits only
// in the draft migration: the drop removes it from there, hides nothing, and
// so has no rule consequence.
func TestReconcileProducedFields_DropOfADraftOnlyColumnIsRemovedFromTheDraft(t *testing.T) {
	live := enabledSplitRule()
	live.State = api.DatasetRuleStatePendingValidation
	m := patchManifest(&[]ProducedFieldEntry{})

	effects := reconcileWith(t, m, live, enrichingRevision(), AppliedColumns{"customer_first": false})
	if effects == nil || !slices.Equal(effects.SoftDeleted, []string{"customer_first"}) || !slices.Equal(effects.Removed, []string{"customer_last"}) {
		t.Fatalf("effects = %+v, want customer_first soft-deleted and customer_last removed", effects)
	}
	if !slices.Equal(effects.Disabling, []string{"first_name"}) || len(effects.Refusing) != 0 {
		t.Errorf("Disabling = %v, Refusing = %v, want only first_name, whose column is applied", effects.Disabling, effects.Refusing)
	}
}

// A drop of nothing but draft-only columns needs no revision: nothing is hidden.
func TestReconcileProducedFields_DraftOnlyDropNeedsNoRevision(t *testing.T) {
	m := patchManifest(&[]ProducedFieldEntry{})

	effects := reconcileWith(t, m, enabledSplitRule(), nil, AppliedColumns{})
	if effects == nil || len(effects.SoftDeleted) != 0 || !slices.Equal(effects.Removed, []string{"customer_first", "customer_last"}) {
		t.Errorf("effects = %+v, want both columns removed from the draft", effects)
	}
}

// Dropping one output field while another takes over its column with a new
// schema retypes that column, as atlas's draft merge stamps the new schema
// over it.
func TestReconcileProducedFields_ColumnTakenOverWithAnotherSchemaIsRetyped(t *testing.T) {
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "Integer"}))
	live.State = api.DatasetRuleStateEnabled
	declared := []ProducedFieldEntry{
		{RuleFieldName: "last_name", DatasetFieldName: "customer_first", FieldSchema: map[string]interface{}{"type": "String"}},
	}
	m := patchManifest(&declared)

	effects := reconcile(t, m, live, enrichingRevision())
	if effects == nil || !slices.Equal(effects.Retyped, []string{"customer_first"}) || len(effects.SoftDeleted)+len(effects.Removed) != 0 {
		t.Errorf("effects = %+v, want customer_first retyped and nothing soft-deleted", effects)
	}
}

// Another field the candidate binds to the soft-deleted column refuses the
// promotion, alongside the dropped output's own exemption.
func TestReconcileProducedFields_AnotherBindingOfTheSoftDeletedColumnRefusesThePromotion(t *testing.T) {
	live := enabledSplitRule()
	live.ColumnMappingDict["full_name"] = "customer_last"
	m := patchManifest(keepFirstName())

	effects := reconcile(t, m, live, enrichingRevision())
	if effects == nil || !slices.Equal(effects.Refusing, []string{"full_name"}) || !slices.Equal(effects.Disabling, []string{"last_name"}) {
		t.Errorf("effects = %+v, want full_name refusing beside last_name disabling", effects)
	}
}

// A row filter reading the soft-deleted column refuses the promotion: the
// manifest's when it sends one, else the live rule's.
func TestReconcileProducedFields_ARowFilterReadingTheSoftDeletedColumnRefusesThePromotion(t *testing.T) {
	readsLast := &row_filters.Filter{Conditions: []row_filters.Condition{{ColumnName: "customer_last", Operator: "is_not_empty"}}}

	m := patchManifest(keepFirstName())
	m.Spec.RowFilter = readsLast
	if effects := reconcile(t, m, enabledSplitRule(), enrichingRevision()); effects == nil || !effects.RowFilterRefusing {
		t.Errorf("manifest filter: effects = %+v, want the row filter refusing", effects)
	}

	live := enabledSplitRule()
	live.RowFilter = &api.RowFilter{Conditions: &[]api.RowFilterCondition{{ColumnName: "customer_last", Operator: "is_not_empty"}}}
	m = patchManifest(keepFirstName())
	if effects := reconcile(t, m, live, enrichingRevision()); effects == nil || !effects.RowFilterRefusing {
		t.Errorf("live filter: effects = %+v, want the row filter refusing", effects)
	}

	m = patchManifest(keepFirstName())
	m.RowFilterSet = true
	if effects := reconcile(t, m, live, enrichingRevision()); effects == nil || effects.RowFilterRefusing {
		t.Errorf("removed filter: effects = %+v, want no row filter refusal", effects)
	}
}

// A refused promotion disables only an enabled rule; one in error keeps its state.
func TestReconcileProducedFields_ARefusedErroredRuleIsNotDisabled(t *testing.T) {
	live := liveDetail(liveField("full_name_fixed", "name_fixed", map[string]interface{}{"type": "String"}))
	live.State = api.DatasetRuleStateError
	live.ColumnMappingDict = map[string]string{"full_name": "name", "full_name_fixed": "name_fixed"}
	m := patchManifest(&[]ProducedFieldEntry{})

	effects := reconcile(t, m, live, enrichingRevision())
	if effects == nil || !slices.Equal(effects.Refusing, []string{"full_name_fixed"}) || effects.LiveReadsHidden {
		t.Fatalf("effects = %+v, want full_name_fixed refusing without a live disable", effects)
	}
	if got := FormatProducedFieldEffects(effects); strings.Contains(got, "disabled for reading a hidden column") {
		t.Errorf("an errored rule is not disabled by the migrator:\n%s", got)
	}
}

// A paused rule's clear reads no revision, so none is fetched for it.
func TestNeedsRuleRevision_PausedClearFetchesNone(t *testing.T) {
	live := liveDetail(liveField("first_name", "customer_first", map[string]interface{}{"type": "String"}))
	live.State = api.DatasetRuleStateDisabled
	if NeedsRuleRevision(patchManifest(&[]ProducedFieldEntry{}), live) {
		t.Error("NeedsRuleRevision = true, want false for a paused rule's clear")
	}
}

func TestFormatProducedFieldEffects(t *testing.T) {
	if got := FormatProducedFieldEffects(nil); got != "" {
		t.Errorf("nil effects = %q, want empty", got)
	}
	base := ProducedFieldEffects{DatasetID: 7, SoftDeleted: []string{"customer_last"}}
	cases := []struct {
		name    string
		mutate  func(e *ProducedFieldEffects)
		want    []string
		notWant []string
	}{
		{
			name:    "disabling",
			mutate:  func(e *ProducedFieldEffects) { e.Disabling = []string{"last_name"} },
			want:    []string{"soft-deleted : customer_last", "rule         : disabled", "other rules  : every enabled rule", "once the candidate's validation passes", "--table-id 7 --issue-type needs_review_migration"},
			notWant: []string{"promotion refused", "stays paused"},
		},
		{
			name: "refusing an enabled rule",
			mutate: func(e *ProducedFieldEffects) {
				e.Refusing, e.RowFilterRefusing, e.LiveReadsHidden = []string{"last_name"}, true, true
			},
			want:    []string{"still binds last_name to a soft-deleted column and keeps a row filter that reads one", "candidate is marked failed", "the rule is disabled for reading a hidden column"},
			notWant: []string{"stays paused"},
		},
		{
			name:    "refusing a rule that is not enabled",
			mutate:  func(e *ProducedFieldEffects) { e.Refusing = []string{"last_name"} },
			want:    []string{"promotion refused"},
			notWant: []string{"disabled for reading a hidden column"},
		},
		{
			name:    "paused",
			mutate:  func(e *ProducedFieldEffects) { e.Paused = true },
			want:    []string{"stays paused", "next         : apply the table's draft migration"},
			notWant: []string{"candidate", "promotion"},
		},
		{
			name: "paused, draft-only",
			mutate: func(e *ProducedFieldEffects) {
				e.Paused, e.SoftDeleted, e.Removed = true, nil, []string{"customer_last"}
			},
			want:    []string{"removed      : customer_last from the table's draft migration"},
			notWant: []string{"soft-deleted", "other rules", "next"},
		},
		{
			name: "retype only",
			mutate: func(e *ProducedFieldEffects) {
				e.SoftDeleted, e.Retyped = nil, []string{"customer_first"}
			},
			want:    []string{"retyped      : customer_first"},
			notWant: []string{"soft-deleted", "rule  ", "other rules"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := base
			tc.mutate(&e)
			got := FormatProducedFieldEffects(&e)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in\n%s", w, got)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(got, w) {
					t.Errorf("unexpected %q in\n%s", w, got)
				}
			}
		})
	}
}
