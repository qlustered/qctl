package inbound_emails //nolint:revive // Established package-path style in this repo.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// Verdicts are an inbound email's authentication, spam and virus verdicts as
// the detail route reports them.
type Verdicts struct {
	SPF   *string `json:"spf"`
	DKIM  *string `json:"dkim"`
	DMARC *string `json:"dmarc"`
	Spam  *string `json:"spam"`
	Virus *string `json:"virus"`
}

// VerdictsOf returns the verdicts of d.
func VerdictsOf(d *Detail) Verdicts {
	return Verdicts{
		SPF: d.SpfVerdict, DKIM: d.DkimVerdict, DMARC: d.DmarcVerdict,
		Spam: d.SpamVerdict, Virus: d.VirusVerdict,
	}
}

// QuarantinedAttachment is one attachment for WriteQuarantined.
type QuarantinedAttachment struct {
	EmailID     int
	PartIndex   int
	FileName    string // the sender's file name; only its extension reaches the path
	ContentType string
	Data        []byte
	Verdicts    Verdicts
	// DownloadedAt is recorded in UTC.
	DownloadedAt time.Time
}

// quarantineMeta is the content of <index>.meta.json.
type quarantineMeta struct {
	InboundEmailID   int      `json:"inbound_email_id"`
	PartIndex        int      `json:"part_index"`
	OriginalFileName string   `json:"original_file_name"`
	ContentType      string   `json:"content_type"`
	Size             int      `json:"size"`
	SHA256           string   `json:"sha256"`
	Verdicts         Verdicts `json:"verdicts"`
	DownloadedAt     string   `json:"downloaded_at"`
}

// QuarantineDir returns $HOME/.qctl/quarantine/inbound-emails.
func QuarantineDir() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "quarantine", "inbound-emails"), nil
}

// WriteQuarantined writes a's bytes to
// <QuarantineDir>/<email-id>/<index>[.<ext>].quarantined and its metadata to
// <index>.meta.json beside it, both mode 0400, in directories set to mode
// 0700, and returns the data file's path. ext is the lower-cased extension of
// a.FileName when it is 1 to 10 of [a-z0-9]. An existing metadata file or
// data file of that part, whatever its extension, is bad usage (exit 2)
// unless force, which removes them all first.
func WriteQuarantined(a QuarantinedAttachment, force bool) (string, error) {
	if a.EmailID <= 0 || a.PartIndex < 0 {
		return "", fmt.Errorf("invalid quarantine target: email %d, part %d", a.EmailID, a.PartIndex)
	}
	dir, err := ensureQuarantineDir(a.EmailID)
	if err != nil {
		return "", err
	}
	base := strconv.Itoa(a.PartIndex)
	if ext := quarantineExt(a.FileName); ext != "" {
		base += "." + ext
	}
	dataPath := filepath.Join(dir, base+".quarantined")
	metaPath := filepath.Join(dir, strconv.Itoa(a.PartIndex)+".meta.json")
	existing, err := quarantinedFiles(dir, a.PartIndex)
	if err != nil {
		return "", err
	}
	if !force && len(existing) > 0 {
		return "", alreadyQuarantined(existing[0])
	}

	sum := sha256.Sum256(a.Data)
	meta, err := json.MarshalIndent(quarantineMeta{
		InboundEmailID:   a.EmailID,
		PartIndex:        a.PartIndex,
		OriginalFileName: a.FileName,
		ContentType:      a.ContentType,
		Size:             len(a.Data),
		SHA256:           hex.EncodeToString(sum[:]),
		Verdicts:         a.Verdicts,
		DownloadedAt:     a.DownloadedAt.UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode quarantine metadata: %w", err)
	}
	meta = append(EscapeUnprintableJSON(meta), '\n')
	if err := install(dir, dataPath, a.Data, metaPath, meta, existing); err != nil {
		return "", err
	}
	return dataPath, nil
}

// RefuseQuarantined returns the error WriteQuarantined returns without force
// when part partIndex of email emailID already has a metadata or data file,
// and nil when it has neither. It creates nothing.
func RefuseQuarantined(emailID, partIndex int) error {
	root, err := QuarantineDir()
	if err != nil {
		return err
	}
	existing, err := quarantinedFiles(filepath.Join(root, strconv.Itoa(emailID)), partIndex)
	if err != nil || len(existing) == 0 {
		return err
	}
	return alreadyQuarantined(existing[0])
}

// quarantinedFiles returns the paths in dir of part partIndex's metadata file
// and of its data files, <index>.quarantined and <index>.<ext>.quarantined
// for any ext quarantineExt can return, metadata first. A missing dir has
// none.
func quarantinedFiles(dir string, partIndex int) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("check %s: %w", dir, err)
	}
	index := strconv.Itoa(partIndex)
	var meta, data []string
	for _, entry := range entries {
		name := entry.Name()
		switch name {
		case index + ".meta.json":
			meta = append(meta, filepath.Join(dir, name))
		case index + ".quarantined":
			data = append(data, filepath.Join(dir, name))
		default:
			rest, isPart := strings.CutPrefix(name, index+".")
			ext, isData := strings.CutSuffix(rest, ".quarantined")
			if isPart && isData && ext != "" && quarantineExt("."+ext) == ext {
				data = append(data, filepath.Join(dir, name))
			}
		}
	}
	return append(meta, data...), nil
}

// alreadyQuarantined is the bad-usage error (exit 2) naming an existing file.
func alreadyQuarantined(path string) error {
	return qerrors.NewBadUsagef("file already exists: %s (use --force to overwrite)", path)
}

// install writes data and meta to temporary files in dir, removes the files
// in stale, and renames the temporary files to dataPath and metaPath,
// metadata first. A failed data rename removes the metadata file it placed.
func install(dir, dataPath string, data []byte, metaPath string, meta []byte, stale []string) error {
	dataTmp, err := writeTemp(dir, data)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(dataTmp) }()
	metaTmp, err := writeTemp(dir, meta)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(metaTmp) }()

	for _, target := range stale {
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", target, err)
		}
	}
	if err := os.Rename(metaTmp, metaPath); err != nil {
		return fmt.Errorf("write %s: %w", metaPath, err)
	}
	if err := os.Rename(dataTmp, dataPath); err != nil {
		_ = os.Remove(metaPath)
		return fmt.Errorf("write %s: %w", dataPath, err)
	}
	return nil
}

// ensureQuarantineDir creates <QuarantineDir>/<emailID> and sets it and the
// directories between it and $HOME/.qctl to mode 0700.
func ensureQuarantineDir(emailID int) (string, error) {
	if _, err := config.EnsureQctlDir(); err != nil {
		return "", err
	}
	root, err := QuarantineDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, strconv.Itoa(emailID))
	chain := []string{filepath.Dir(root), root, dir}
	for _, d := range chain {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("create quarantine directory: %w", err)
		}
		// Lstat: a symlink here would redirect the write and the chmod below.
		info, err := os.Lstat(d)
		if err != nil {
			return "", fmt.Errorf("check %s: %w", d, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("refusing to quarantine into %s: it is not a plain directory", d)
		}
	}
	for _, d := range chain {
		if err := os.Chmod(d, 0o700); err != nil {
			return "", fmt.Errorf("restrict %s to mode 0700: %w", d, err)
		}
	}
	return dir, nil
}

// writeTemp writes data to a new mode-0400 file in dir and returns its path.
func writeTemp(dir string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", fmt.Errorf("create temporary file: %w", err)
	}
	name := f.Name()
	fail := func(err error) (string, error) {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		return fail(fmt.Errorf("write temporary file: %w", err))
	}
	if err := f.Sync(); err != nil {
		return fail(fmt.Errorf("sync temporary file: %w", err))
	}
	if err := f.Chmod(0o400); err != nil {
		return fail(fmt.Errorf("restrict temporary file to mode 0400: %w", err))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("close temporary file: %w", err)
	}
	return name, nil
}

// quarantineExt returns the lower-cased extension of the last path element of
// name when it is 1 to 10 of [a-z0-9], else "".
func quarantineExt(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return ""
	}
	ext := strings.ToLower(name[i+1:])
	if len(ext) < 1 || len(ext) > 10 {
		return ""
	}
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return ext
}
