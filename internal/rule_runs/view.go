package rule_runs //nolint:revive // Package name matches the resource domain, as every other domain client does.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/qlustered/qctl/internal/api"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
)

// ManifestKind is the kind describe stamps on the view. It is NOT an `apply -f`
// kind: rule runs are written by the pipeline, never applied.
const ManifestKind = "RuleRun"

// JobRefs names the jobs a run belongs to as kind/<id> references, dry-run
// job first, then composite run job, then ingestion job.
func JobRefs(dryRunJobID, compositeRunJobID, ingestionJobID *int) []string {
	var refs []string
	for _, j := range []struct {
		kind string
		id   *int
	}{
		{"dry-run-job", dryRunJobID},
		{"composite-run-job", compositeRunJobID},
		{"ingestion-job", ingestionJobID},
	} {
		if j.id != nil {
			refs = append(refs, fmt.Sprintf("%s/%d", j.kind, *j.id))
		}
	}
	return refs
}

// JobColumn is JobRefs joined with commas, or "-" for a run with no job.
func JobColumn(r *Run) string {
	refs := JobRefs(r.DryRunJobID, r.CompositeRunJobID, r.IngestionJobID)
	if len(refs) == 0 {
		return "-"
	}
	return strings.Join(refs, ",")
}

// SkipReason is the run's skip reason, or "" when it has none.
func SkipReason(reason *api.RuleRunSkipReason) string {
	if reason == nil {
		return ""
	}
	return string(*reason)
}

// SkipNote explains a skip reason; "" for none or for one this build does not
// know.
func SkipNote(reason *api.RuleRunSkipReason) string {
	if reason == nil {
		return ""
	}
	switch *reason {
	case api.KeyDropReleased:
		return "the file was released past its pre-load key-drop hold, so this missing-record pass expected no missing record and evaluated no rows"
	case api.NoDataRowsReleased:
		return "the file was released past its pre-load no-data-rows hold, so this missing-record pass expected no missing record and evaluated no rows"
	default:
		return ""
	}
}

// RunJobs are the jobs a run belongs to; each is null when the run has none of
// that kind.
type RunJobs struct {
	IngestionJobID    *int `yaml:"ingestion_job_id" json:"ingestion_job_id"`
	CompositeRunJobID *int `yaml:"composite_run_job_id" json:"composite_run_job_id"`
	DryRunJobID       *int `yaml:"dry_run_job_id" json:"dry_run_job_id"`
	AttemptID         *int `yaml:"attempt_id" json:"attempt_id"`
	WorkerJobID       *int `yaml:"worker_job_id" json:"worker_job_id"`
}

// ManifestRule is one configured rule as the run's manifest recorded it.
type ManifestRule struct {
	Position          int    `yaml:"position" json:"position"`
	InstanceName      string `yaml:"instance_name" json:"instance_name"`
	FamilySlug        string `yaml:"family_slug" json:"family_slug"`
	Release           string `yaml:"release" json:"release"`
	RuleKind          string `yaml:"rule_kind" json:"rule_kind"`
	Severity          string `yaml:"severity,omitempty" json:"severity,omitempty"`
	TableRuleID       string `yaml:"table_rule_id" json:"table_rule_id"`
	TableRuleState    string `yaml:"table_rule_state,omitempty" json:"table_rule_state,omitempty"`
	RuleRevisionID    string `yaml:"rule_revision_id" json:"rule_revision_id"`
	RuleRevisionState string `yaml:"rule_revision_state" json:"rule_revision_state"`
	LoadError         bool   `yaml:"load_error,omitempty" json:"load_error,omitempty"`
	IsDryRunSpec      bool   `yaml:"is_dry_run_spec,omitempty" json:"is_dry_run_spec,omitempty"`
	// The fields below are filled at -v and above.
	CodeSha256    *string            `yaml:"code_sha256,omitempty" json:"code_sha256,omitempty"`
	Params        *map[string]any    `yaml:"params,omitempty" json:"params,omitempty"`
	ColumnMapping *map[string]string `yaml:"column_mapping,omitempty" json:"column_mapping,omitempty"`
	RowFilter     *map[string]any    `yaml:"row_filter,omitempty" json:"row_filter,omitempty"`
}

// RunManifest is the rule set the run executed.
type RunManifest struct {
	ID        string         `yaml:"id" json:"id"`
	Sha256    string         `yaml:"sha256" json:"sha256"`
	RuleCount int            `yaml:"rule_count" json:"rule_count"`
	CreatedAt string         `yaml:"created_at" json:"created_at"`
	Rules     []ManifestRule `yaml:"rules" json:"rules"`
	// Environment is filled at -v and above.
	Environment map[string]any `yaml:"environment,omitempty" json:"environment,omitempty"`
}

// RunSpec is what the run executed, and against what.
type RunSpec struct {
	ID                    int            `yaml:"id" json:"id"`
	RunKind               string         `yaml:"run_kind" json:"run_kind"`
	TableID               int            `yaml:"table_id" json:"table_id"`
	CloudSourceID         int            `yaml:"cloud_source_id" json:"cloud_source_id"`
	Jobs                  RunJobs        `yaml:"jobs" json:"jobs"`
	FileID                *int           `yaml:"file_id" json:"file_id"`
	FileSignature         *string        `yaml:"file_signature,omitempty" json:"file_signature,omitempty"`
	SettingsVersionID     int            `yaml:"settings_model_version_id" json:"settings_model_version_id"`
	TableVersionID        int            `yaml:"dataset_version_id" json:"dataset_version_id"`
	ContextModelID        *int           `yaml:"extended_context_aware_model_id,omitempty" json:"extended_context_aware_model_id,omitempty"`
	ContextModelVersionID *int           `yaml:"extended_context_aware_model_version_id,omitempty" json:"extended_context_aware_model_version_id,omitempty"`
	ExecutionContext      map[string]any `yaml:"execution_context" json:"execution_context"`
	Manifest              RunManifest    `yaml:"manifest" json:"manifest"`
}

// RunRows are the run's row counts.
type RunRows struct {
	Evaluated    int `yaml:"evaluated" json:"evaluated"`
	NotEvaluated int `yaml:"not_evaluated" json:"not_evaluated"`
	Clean        int `yaml:"clean" json:"clean"`
	Bad          int `yaml:"bad" json:"bad"`
}

// RunStatus is what the run did.
type RunStatus struct {
	State             string           `yaml:"state" json:"state"`
	SkipReason        string           `yaml:"skip_reason,omitempty" json:"skip_reason,omitempty"`
	SkipNote          string           `yaml:"skip_note,omitempty" json:"skip_note,omitempty"`
	Rows              RunRows          `yaml:"rows" json:"rows"`
	GuestFailureCount int              `yaml:"guest_failure_count" json:"guest_failure_count"`
	RuleLoadErrors    []map[string]any `yaml:"rule_load_errors,omitempty" json:"rule_load_errors,omitempty"`
	ArtifactsUsed     []map[string]any `yaml:"artifacts_used,omitempty" json:"artifacts_used,omitempty"`
	StartedAt         string           `yaml:"started_at" json:"started_at"`
	FinishedAt        string           `yaml:"finished_at,omitempty" json:"finished_at,omitempty"`
}

// RunView is the declarative view describe renders.
type RunView struct {
	APIVersion string               `yaml:"apiVersion" json:"apiVersion"`
	Kind       string               `yaml:"kind" json:"kind"`
	Metadata   pkgmanifest.Metadata `yaml:"metadata" json:"metadata"`
	Spec       RunSpec              `yaml:"spec" json:"spec"`
	Status     RunStatus            `yaml:"status" json:"status"`
}

// ToView converts one run into the describe view. verbose adds each rule's
// code digest, params, column mapping and row filter, and the manifest's
// environment.
func ToView(r *Detail, verbose bool) *RunView {
	labels := map[string]string{
		"dataset_id": strconv.Itoa(r.DatasetID),
		"run_kind":   string(r.RunKind),
	}

	rules := make([]ManifestRule, len(r.Manifest.Entries))
	for i := range r.Manifest.Entries {
		rules[i] = manifestRule(&r.Manifest.Entries[i], verbose)
	}
	manifest := RunManifest{
		ID:        r.Manifest.ID.String(),
		Sha256:    r.Manifest.ManifestSha256,
		RuleCount: r.Manifest.RuleCount,
		CreatedAt: r.Manifest.CreatedAt.UTC().Format(time.RFC3339),
		Rules:     rules,
	}
	if verbose {
		manifest.Environment = r.Manifest.Environment
	}

	finished := ""
	if r.FinishedAt != nil {
		finished = r.FinishedAt.UTC().Format(time.RFC3339)
	}
	var loadErrors []map[string]any
	if r.RuleLoadErrors != nil {
		loadErrors = *r.RuleLoadErrors
	}
	var artifacts []map[string]any
	if r.ArtifactsUsed != nil {
		artifacts = *r.ArtifactsUsed
	}

	return &RunView{
		APIVersion: pkgmanifest.APIVersionV1,
		Kind:       ManifestKind,
		Metadata: pkgmanifest.Metadata{
			Name:        fmt.Sprintf("rule-run-%d", r.ID),
			Labels:      labels,
			Annotations: map[string]string{"rule_run_id": strconv.Itoa(r.ID)},
		},
		Spec: RunSpec{
			ID:            r.ID,
			RunKind:       string(r.RunKind),
			TableID:       r.DatasetID,
			CloudSourceID: r.DataSourceModelID,
			Jobs: RunJobs{
				IngestionJobID:    r.IngestionJobID,
				CompositeRunJobID: r.CompositeRunJobID,
				DryRunJobID:       r.DryRunJobID,
				AttemptID:         r.AttemptID,
				WorkerJobID:       r.WorkerJobID,
			},
			FileID:                r.StoredItemID,
			FileSignature:         r.StoredItemSignature,
			SettingsVersionID:     r.SettingsModelVersionID,
			TableVersionID:        r.DatasetVersionID,
			ContextModelID:        r.ExtendedContextAwareModelID,
			ContextModelVersionID: r.ExtendedContextAwareModelVersionID,
			ExecutionContext:      r.ExecutionContext,
			Manifest:              manifest,
		},
		Status: RunStatus{
			State:      string(r.State),
			SkipReason: SkipReason(r.SkipReason),
			SkipNote:   SkipNote(r.SkipReason),
			Rows: RunRows{
				Evaluated:    r.RowsEvaluated,
				NotEvaluated: r.RowsNotEvaluated,
				Clean:        r.RowsClean,
				Bad:          r.RowsBad,
			},
			GuestFailureCount: r.GuestFailureCount,
			RuleLoadErrors:    loadErrors,
			ArtifactsUsed:     artifacts,
			StartedAt:         r.StartedAt.UTC().Format(time.RFC3339),
			FinishedAt:        finished,
		},
	}
}

func manifestRule(e *api.RuleRunManifestEntrySchema, verbose bool) ManifestRule {
	rule := ManifestRule{
		Position:          e.Position,
		InstanceName:      e.InstanceName,
		FamilySlug:        e.FamilySlug,
		Release:           e.Release,
		RuleKind:          e.RuleKind,
		TableRuleID:       e.DatasetRuleID,
		RuleRevisionID:    e.RuleRevisionID,
		RuleRevisionState: e.RuleRevisionState,
	}
	if e.Severity != nil {
		rule.Severity = string(*e.Severity)
	}
	if e.DatasetRuleState != nil {
		rule.TableRuleState = *e.DatasetRuleState
	}
	if e.LoadError != nil {
		rule.LoadError = *e.LoadError
	}
	if e.IsDryRunSpec != nil {
		rule.IsDryRunSpec = *e.IsDryRunSpec
	}
	if verbose {
		rule.CodeSha256 = e.CodeSha256
		rule.Params = e.Params
		rule.ColumnMapping = e.ColumnMapping
		rule.RowFilter = e.RowFilter
	}
	return rule
}
