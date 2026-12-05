package alert

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/stored_items"
	"github.com/qlustered/qctl/internal/terminal"
)

// uploadFileFlag is the resolve flag naming the local file upload_file_again
// sends.
const uploadFileFlag = "upload-file"

// uploadFileAgain is the action whose response carries an upload URL.
const uploadFileAgain = string(api.AlertActionUploadFileAgain)

// reupload is what --upload-file did: the file it wrote and the ingestion job
// its publish names, nil when the publish named none.
type reupload struct {
	storedItemID   int
	ingestionJobID *int
}

// checkUploadFile refuses, with exit 1, a --upload-file path that cannot be
// read as a file, and accepts "".
func checkUploadFile(path string) error {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("failed to access --%s: %w", uploadFileFlag, err)
	}
	if info.IsDir() {
		return fmt.Errorf("--%s %s is a directory, not a file", uploadFileFlag, path)
	}
	return nil
}

// warnUnlikeName writes a warning to errOut when the base name of path is the
// name of none of alert's files, and nothing when path is "" or the alert
// names no file.
func warnUnlikeName(errOut io.Writer, alert *alerts.AlertFull, path string) {
	if path == "" || alert.StoredItemsToAlerts == nil {
		return
	}
	base := filepath.Base(path)
	var names []string
	for _, link := range *alert.StoredItemsToAlerts {
		if link.FileName == nil || *link.FileName == "" {
			continue
		}
		if *link.FileName == base {
			return
		}
		names = append(names, *link.FileName)
	}
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(errOut, "Warning: %s is not the name of the alert's file (%s); its bytes are stored under that file's name.\n",
		terminal.Sanitize(base), terminal.Sanitize(names[0]))
}

// uploadAgain sends path to the upload URL in result and publishes the file
// for ingestion, writing progress to out. It does nothing and returns nil
// when path is "".
func uploadAgain(out io.Writer, ctx *cmdutil.CommandContext, alertID int, result *alerts.ResolveResult, path string,
) (*reupload, error) {
	if path == "" {
		return nil, nil
	}
	target := result.StoredItemURL
	if target == nil {
		return nil, fmt.Errorf("alert %d: the server accepted %s but returned no upload URL; nothing was uploaded",
			alertID, uploadFileAgain)
	}
	client, err := stored_items.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return nil, fmt.Errorf("failed to create stored items client: %w", err)
	}
	rerun := fmt.Sprintf("qctl alert resolve %d --action %s --%s %s", alertID, uploadFileAgain, uploadFileFlag, path)
	if target.Msg != nil && *target.Msg != "" {
		fmt.Fprintf(out, "Note: %s\n", terminal.Sanitize(*target.Msg))
	}
	fmt.Fprintf(out, "Uploading %s to file %d...\n", path, target.ID)
	if err := client.UploadFile(target, path); err != nil {
		return nil, fmt.Errorf("failed to upload %s to file %d: %w\n\nThe alert stays open. To try again:\n  %s",
			path, target.ID, err, rerun)
	}
	fmt.Fprintf(out, "Publishing file %d for ingestion...\n", target.ID)
	jobID, err := client.PublishStoredItemForIngestion(ctx.Credential.AccessToken, target.ID, nil)
	if err != nil {
		return nil, fmt.Errorf("file %d was uploaded, but publishing it for ingestion failed: %w\n\n"+
			"The alert stays open. To upload and publish again:\n  %s", target.ID, err, rerun)
	}
	return &reupload{storedItemID: target.ID, ingestionJobID: jobID}, nil
}

// report records r's file and ingestion job in doc, and writes to out the
// ingestion job and the command that follows it. A nil r does nothing, and
// one whose publish named no job writes nothing.
func (r *reupload) report(out io.Writer, doc *resolvedAlert) {
	if r == nil {
		return
	}
	doc.StoredItemID = r.storedItemID
	doc.IngestionJobID = r.ingestionJobID
	if r.ingestionJobID == nil {
		return
	}
	fmt.Fprintf(out, "Ingestion job %d loads file %d.\n", *r.ingestionJobID, r.storedItemID)
	fmt.Fprintf(out, "  Next: qctl describe ingestion-job %d\n", *r.ingestionJobID)
}

// refuseUploadInManifest refuses, with exit 2, a document of alert alertID
// whose action is upload_file_again.
func refuseUploadInManifest(alertID int, action string) error {
	if action != uploadFileAgain {
		return nil
	}
	return qerrors.NewBadUsagef("action %s uploads a file, which a manifest cannot carry; run it with the flag:\n"+
		"  qctl alert resolve %d --action %s --%s <path>", uploadFileAgain, alertID, uploadFileAgain, uploadFileFlag)
}
