// Package diff implements `qctl diff -f` — preview what `apply -f` would
// change, without applying (the kubectl diff analog).
package diff

import (
	"bytes"
	stderrors "errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"github.com/qlustered/qctl/internal/rule_templates"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

// diffFunc previews one document of a manifest kind.
type diffFunc func(cmd *cobra.Command, doc document) error

// diffKinds is diff's dispatch table — deliberately a subset of apply's.
var diffKinds = map[string]diffFunc{
	"BusinessUnit":      diffBusinessUnit,
	"CloudSource":       diffCloudSource,
	"Deliverable":       diffDeliverable,
	"StandardField":     diffConcept,
	"LinkedTable":       diffLinkedTable,
	"Table":             diffTable,
	"TableKind":         diffTableKind,
	"TableRule":         diffTableRule,
	"TableRuleTemplate": diffTableRuleTemplate,
	"TableSchema":       diffTableSchema,
	"TableSeries":       diffTableSeries,
}

func diffKindNames() []string {
	names := make([]string, 0, len(diffKinds))
	for k := range diffKinds {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// NewCommand creates the diff command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "diff",
		Short:       "Preview what apply -f would change without applying",
		Annotations: cmdutil.WithFormats(catalog.Dispatcher(diffKindNames()), "table", "json", "yaml"),
		Long: `Preview the changes 'qctl apply -f' would make, without applying them.

Reads the manifest, fetches the live resource, and prints what apply would
send. A kind apply writes in one request prints a field-level old -> new diff
followed by the exact request body; TableSeries and Deliverable, which apply
writes in several, print each request in order, as described below.
Read-only: nothing is applied and no confirmation is asked.

Currently supports kind: BusinessUnit, CloudSource, Deliverable,
StandardField, Table, TableKind, TableRule in patch mode (metadata.id set),
TableRuleTemplate, TableSchema, TableSeries, and LinkedTable (kind:
CompositeDataset is an alias).
Other kinds, and instantiate-mode TableRule manifests, are rejected.

CloudSource runs the checks and reads apply runs, then prints, for an update,
the source and its table, any warning, one line per changed field (a
credential's value is never shown), the side effects apply would warn of, and
the PATCH request; for a create, the POST request. In both requests every
credential and simple_url value prints as "(secret, not shown)".

TableSeries prints the ordered series, membership and deadline schedule
requests. A planned create uses <created-series-id> for the UUID the server
will assign. A deadline schedule PATCH is first sent to the server's preview,
which writes nothing, for the period of the stored schedule; after the requests,
each value, switch and date it changes prints as "<step> <column>: old → new".
A create or a frequency change prints a note instead of a preview.

Deliverable prints every request apply would send, in order, then any notes;
when nothing would change it prints the notes on stderr and exits 0.
A deliverable's basic fields are not versioned: the PATCH that changes them
takes effect as soon as apply sends it. The sheet and column binding writes
spec.sheets plans come last. Ids the server will assign print as
<created-deliverable-id>, <uploaded-template-id>, <created-revision-id> and
<created-sheet-binding-id>, and those of the bindings a created release
copies as <copied-sheet-binding-id> and <copied-column-binding-id>. diff
never uploads the template.

A LinkedTable manifest is first sent to the server with validate_only=true,
which persists nothing; a manifest that fails exits 2 with its errors, as
'qctl apply linked-table --validate-only' does. A valid one is compared with
the latest spec revision of the table named metadata.name, or, when no table
has that name, listed field by field as additions.

A TableRuleTemplate is previewed on the table --table or --table-id names;
one of them is required, and both, like --write-mappings and -o json|yaml,
are refused for every other kind. Each run has the server plan the template
and store the plan as a NEW rule merge in state previewed ('qctl describe
rule-merge <id> --table-id <id>' reads it back), so it changes nothing on the
table but does persist that row, and it needs both the DATASET_RULE_EDIT
and the RULE_INSTANTIATE permission, which the agent role has. The plan
shows, per template entry, its action (created, replaced, kept, skipped,
conflict) with the reason, its release, field bindings, produced columns and
effects, then the table rules the template does not name, built-in rules
left out; apply blockers come first. After the plan:
  - NEXT STEPS: for each skipped item, what it waits on or the command that
    moves it on;
  - COLUMN MAPPINGS TO ADD: for each unmapped item, the column_mapping keys
    to add to its template entry, with the candidate columns as comments;
    --write-mappings inserts them into the file itself, with EMPTY values
    the template refuses until each is set;
  - UNRESOLVED CONFLICTS: for every other conflict, a fill-in
    RuleMergeResolution document for 'qctl apply --resolutions'.
-o json and -o yaml print the stored merge as the server sent it on stdout,
with the same exit code, and move every other line to stderr.

A file of several documents previews each one, in file order. A document
whose preview prints anything is headed "# <file>[N]: <Kind>/<name>" on that
stream. Each is compared with what the server holds now, not with what the
documents before it would leave once applied. A document that fails does not
stop the next; the run then exits with the first failure's code and lists
every failed document. Before any request, every document must parse and
have a kind diff supports, or the file is refused with exit 2; a
TableRuleTemplate must be alone in its file.

Exit codes (kubectl diff contract):
  0  no differences (nothing is printed on stdout)
  1  differences found (the diff is on stdout; stderr stays empty)
For a TableRuleTemplate: 0 when no item is created, replaced or a conflict
("Nothing to do" and the next steps of skipped items go to stderr); 1 when an
item is created or replaced; 2 when an item is a conflict, with the plan on
stdout. Apply blockers are shown but do not change the exit code.
Real failures use qctl's typed exit codes (2 bad usage, 3 not found,
4 unauthorized, 5 API incompatible). Unlike kubectl, a generic runtime
failure also exits 1 — distinguishable by its stderr output.

Examples:
  qctl diff -f business-units.yaml
  qctl diff -f cloud-sources.yaml
  qctl diff -f deliverable.yaml
  qctl diff -f table.yaml
  qctl diff -f table-kind.yaml
  qctl diff -f table-rule.yaml
  qctl diff -f rule-template.yaml --table-id 42
  qctl diff -f rule-template.yaml --table orders --write-mappings
  qctl diff -f table-schema.yaml
  qctl diff -f table-series.yaml
  qctl diff -f linked-table.yaml`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			filePath, _ := cmd.Flags().GetString("filename")
			if filePath == "" {
				return qerrors.NewBadUsage("filename is required (-f or --filename)\n\nUsage:\n  qctl diff -f <file.yaml>")
			}
			return genericDiff(cmd, filePath)
		},
	}
	cmd.Flags().StringP("filename", "f", "", "Path to the YAML manifest file (required)")
	cmdutil.AddTableFlags(cmd, "TableRuleTemplate: target table")
	cmd.Flags().Bool("write-mappings", false, "TableRuleTemplate: insert the column_mapping keys an unmapped item needs into the file, with empty values")
	return cmd
}

// document is one YAML document of a diff -f file.
type document struct {
	// Data is this document's YAML.
	Data []byte
	// Source names the document in messages: the -f file, or "<file>[N]" in a
	// file that holds several.
	Source string
	// Path is the -f file.
	Path string
}

// plannedDocument is a document with the diffFunc its kind dispatches to.
type plannedDocument struct {
	doc     document
	preview diffFunc
	// label is "<Kind>/<name>", or "<Kind>" for a document with no name.
	label string
}

// genericDiff previews every document of filePath in file order. It refuses
// the whole file, exit 2 and before any request, when the file does not split
// into documents, when a document does not parse or has a kind diffKinds does
// not hold, or when a TableRuleTemplate shares the file.
func genericDiff(cmd *cobra.Command, filePath string) error {
	if strings.ToLower(filepath.Ext(filePath)) == ".py" {
		return qerrors.NewBadUsagef("diff takes YAML manifests, not Python rule files: %s", filePath)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("failed to read file %s: %w", filePath, err)
	}
	raw, err := pkgmanifest.SplitDocuments(data)
	if err != nil {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "failed to parse manifest")
	}
	if len(raw) == 0 {
		return qerrors.NewBadUsagef("no YAML documents found in %s", filePath)
	}
	planned := make([]plannedDocument, 0, len(raw))
	for i, b := range raw {
		doc := document{Data: b, Source: filePath, Path: filePath}
		if len(raw) > 1 {
			doc.Source = fmt.Sprintf("%s[%d]", filePath, i+1)
		}
		p, err := planDocument(cmd, doc, len(raw))
		if err != nil {
			return err
		}
		planned = append(planned, p)
	}
	if len(planned) == 1 {
		return planned[0].preview(cmd, planned[0].doc)
	}
	return diffDocuments(cmd, planned)
}

// planDocument finds doc's diffFunc and refuses a template-only option on a
// document of another kind. In a file of total documents, its errors name doc.
func planDocument(cmd *cobra.Command, doc document, total int) (plannedDocument, error) {
	inFile := func(err error) error {
		if total == 1 {
			return err
		}
		return qerrors.Wrap(qerrors.ExitBadUsage, err, doc.Source)
	}
	manifest, err := pkgmanifest.LoadBytes(doc.Data)
	if err != nil {
		return plannedDocument{}, inFile(qerrors.Wrap(qerrors.ExitBadUsage, err, "failed to parse manifest"))
	}
	kind := pkgmanifest.CanonicalKind(manifest.Kind)
	preview, ok := diffKinds[kind]
	if !ok {
		return plannedDocument{}, inFile(qerrors.NewBadUsagef("diff is not yet supported for kind %q (supported: %s; TableRule in patch mode only)",
			manifest.Kind, strings.Join(diffKindNames(), ", ")))
	}
	if kind == rule_templates.Kind {
		if total > 1 {
			return plannedDocument{}, qerrors.NewBadUsagef("%s holds %d documents, and a %s must be the only document in its file; "+
				"preview each template from its own file", doc.Path, total, rule_templates.Kind)
		}
	} else if err := refuseTemplateOptions(cmd, kind); err != nil {
		return plannedDocument{}, err
	}
	label := terminal.Sanitize(manifest.Kind)
	if name := manifest.Metadata.Ref(); name != "" {
		label += "/" + strings.ReplaceAll(terminal.Sanitize(name), "\n", `\n`)
	}
	return plannedDocument{doc: doc, preview: preview, label: label}, nil
}

// diffDocuments previews docs in order. Each document's stdout and stderr are
// written, when not empty, after a "# <source>: <label>" line on the same
// stream. A failing document does not stop the next; one interrupted ends the
// run with its error.
//
// It returns a *multiDocError when a document failed, ErrDiffDifferences when
// a document differs, and nil otherwise.
func diffDocuments(cmd *cobra.Command, docs []plannedDocument) error {
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	defer func() {
		cmd.SetOut(out)
		cmd.SetErr(errOut)
	}()
	var outStarted, errStarted, differ bool
	var failures []docFailure
	for _, d := range docs {
		var docOut, docErr bytes.Buffer
		cmd.SetOut(&docOut)
		cmd.SetErr(&docErr)
		err := d.preview(cmd, d.doc)
		header := fmt.Sprintf("# %s: %s\n", terminal.Sanitize(d.doc.Source), d.label)
		writeSection(out, &outStarted, header, docOut.Bytes())
		writeSection(errOut, &errStarted, header, docErr.Bytes())
		var interrupted *qerrors.Interrupted
		switch {
		case err == nil:
		case stderrors.Is(err, qerrors.ErrDiffDifferences):
			differ = true
		case stderrors.As(err, &interrupted):
			return err
		default:
			failures = append(failures, docFailure{label: d.doc.Source + ": " + d.label, err: err})
		}
	}
	switch {
	case len(failures) > 0:
		return &multiDocError{total: len(docs), failures: failures}
	case differ:
		return qerrors.ErrDiffDifferences
	}
	return nil
}

// writeSection writes header and body to w when body is not empty, after a
// blank line when *started is true, and then sets *started.
func writeSection(w io.Writer, started *bool, header string, body []byte) {
	if len(body) == 0 {
		return
	}
	if *started {
		fmt.Fprintln(w)
	}
	*started = true
	fmt.Fprint(w, header)
	_, _ = w.Write(body)
}

// docFailure is a document's label and its error.
type docFailure struct {
	label string
	err   error
}

// multiDocError lists the documents that failed. Its exit code is the first
// failure's.
type multiDocError struct {
	total    int
	failures []docFailure
}

func (e *multiDocError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d documents failed:", len(e.failures), e.total)
	for _, f := range e.failures {
		msg := f.err.Error()
		if msg == "" {
			msg = "failed; see its output above"
		}
		fmt.Fprintf(&b, "\n  %s: %s", f.label, msg)
	}
	return b.String()
}

func (e *multiDocError) Unwrap() error { return e.failures[0].err }
