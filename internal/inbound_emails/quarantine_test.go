package inbound_emails //nolint:revive // Established package-path style in this repo.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	qerrors "github.com/qlustered/qctl/internal/errors"
)

func strPtr(s string) *string { return &s }

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func quarantineHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func testAttachment(name string, data string) QuarantinedAttachment {
	return QuarantinedAttachment{
		EmailID: 42, PartIndex: 3, FileName: name, ContentType: "text/csv", Data: []byte(data),
		Verdicts:     Verdicts{SPF: strPtr("PASS"), DKIM: strPtr("PASS"), DMARC: nil, Spam: strPtr("PASS"), Virus: strPtr("PASS")},
		DownloadedAt: time.Date(2026, 11, 28, 12, 30, 0, 0, time.FixedZone("CET", 3600)),
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

func TestQuarantineDir(t *testing.T) {
	home := quarantineHome(t)
	dir, err := QuarantineDir()
	if err != nil {
		t.Fatalf("QuarantineDir: %v", err)
	}
	if want := filepath.Join(home, ".qctl", "quarantine", "inbound-emails"); dir != want {
		t.Errorf("QuarantineDir = %s, want %s", dir, want)
	}
}

func TestWriteQuarantinedPathsModesAndMeta(t *testing.T) {
	home := quarantineHome(t)
	path, err := WriteQuarantined(testAttachment("../../evil.CSV", "a,b\n"), false)
	if err != nil {
		t.Fatalf("WriteQuarantined: %v", err)
	}
	emailDir := filepath.Join(home, ".qctl", "quarantine", "inbound-emails", "42")
	if want := filepath.Join(emailDir, "3.csv.quarantined"); path != want {
		t.Errorf("path = %s, want %s", path, want)
	}
	for _, d := range []string{
		filepath.Join(home, ".qctl"), filepath.Join(home, ".qctl", "quarantine"),
		filepath.Join(home, ".qctl", "quarantine", "inbound-emails"), emailDir,
	} {
		if m := mode(t, d); m != 0o700 {
			t.Errorf("%s mode = %o, want 700", d, m)
		}
	}
	metaPath := filepath.Join(emailDir, "3.meta.json")
	for _, f := range []string{path, metaPath} {
		if m := mode(t, f); m != 0o400 {
			t.Errorf("%s mode = %o, want 400", f, m)
		}
	}
	entries, err := os.ReadDir(emailDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("email dir holds %v, want only the data and meta files", entries)
	}
	if data, _ := os.ReadFile(path); string(data) != "a,b\n" {
		t.Errorf("data = %q", data)
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]interface{}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("meta %s: %v", raw, err)
	}
	want := map[string]interface{}{
		"inbound_email_id": 42.0, "part_index": 3.0, "original_file_name": "../../evil.CSV",
		"content_type": "text/csv", "size": 4.0, "sha256": sha256Hex("a,b\n"),
		"downloaded_at": "2026-11-28T11:30:00Z",
	}
	for key, value := range want {
		if meta[key] != value {
			t.Errorf("meta[%s] = %v, want %v", key, meta[key], value)
		}
	}
	verdicts, _ := meta["verdicts"].(map[string]interface{})
	if verdicts["spf"] != "PASS" || verdicts["virus"] != "PASS" || verdicts["dmarc"] != nil {
		t.Errorf("verdicts = %v", meta["verdicts"])
	}
	if _, present := verdicts["dmarc"]; !present {
		t.Errorf("a null verdict is omitted: %v", verdicts)
	}
}

func TestWriteQuarantinedExtensionlessNames(t *testing.T) {
	quarantineHome(t)
	for i, name := range []string{"noext", "a.toolongextension1", ""} {
		a := testAttachment(name, "x")
		a.PartIndex = i
		path, err := WriteQuarantined(a, false)
		if err != nil {
			t.Fatalf("WriteQuarantined(%q): %v", name, err)
		}
		if got, want := filepath.Base(path), strconv.Itoa(i)+".quarantined"; got != want {
			t.Errorf("WriteQuarantined(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestWriteQuarantinedRefusesAnExistingFileWithoutForce(t *testing.T) {
	quarantineHome(t)
	first, err := WriteQuarantined(testAttachment("x.csv", "first"), false)
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	_, err = WriteQuarantined(testAttachment("x.csv", "second"), false)
	if qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Fatalf("second write err = %v, want exit 2", err)
	}
	if data, _ := os.ReadFile(first); string(data) != "first" {
		t.Errorf("refused write changed the file: %q", data)
	}
	assertNoTempFiles(t, filepath.Dir(first))

	// A meta file alone also blocks the write.
	if err := os.Chmod(first, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteQuarantined(testAttachment("x.csv", "third"), false); qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Errorf("write over a lone meta file err = %v, want exit 2", err)
	}
}

func TestWriteQuarantinedForceReplacesBoth(t *testing.T) {
	quarantineHome(t)
	first, err := WriteQuarantined(testAttachment("x.csv", "first"), false)
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	second, err := WriteQuarantined(testAttachment("x.csv", "second!"), true)
	if err != nil {
		t.Fatalf("forced write: %v", err)
	}
	if second != first {
		t.Errorf("forced path = %s, want %s", second, first)
	}
	if data, _ := os.ReadFile(second); string(data) != "second!" {
		t.Errorf("data = %q", data)
	}
	if m := mode(t, second); m != 0o400 {
		t.Errorf("mode = %o", m)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(second), "3.meta.json"))
	var meta struct {
		Size   int    `json:"size"`
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Size != 7 || meta.SHA256 != sha256Hex("second!") {
		t.Errorf("meta = %+v", meta)
	}
	assertNoTempFiles(t, filepath.Dir(second))
}

func TestWriteQuarantinedTightensExistingDirectories(t *testing.T) {
	home := quarantineHome(t)
	emailDir := filepath.Join(home, ".qctl", "quarantine", "inbound-emails", "42")
	if err := os.MkdirAll(emailDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteQuarantined(testAttachment("x.csv", "x"), false); err != nil {
		t.Fatalf("WriteQuarantined: %v", err)
	}
	for _, d := range []string{filepath.Join(home, ".qctl", "quarantine"), filepath.Dir(emailDir), emailDir} {
		if m := mode(t, d); m != 0o700 {
			t.Errorf("%s mode = %o, want 700", d, m)
		}
	}
}

func TestWriteQuarantinedRefusesASymlinkedDirectory(t *testing.T) {
	home := quarantineHome(t)
	elsewhere := t.TempDir()
	if err := os.Chmod(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(home, ".qctl", "quarantine", "inbound-emails")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(parent, "42")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteQuarantined(testAttachment("x.csv", "x"), false); err == nil {
		t.Fatal("WriteQuarantined followed a symlinked email directory")
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("files landed in the symlink target: %v", entries)
	}
	if m := mode(t, elsewhere); m != 0o755 {
		t.Errorf("symlink target mode = %o, want it untouched at 755", m)
	}
}

func TestWriteQuarantinedRejectsABadTarget(t *testing.T) {
	quarantineHome(t)
	a := testAttachment("x.csv", "x")
	a.EmailID = 0
	if _, err := WriteQuarantined(a, false); err == nil {
		t.Error("email id 0 accepted")
	}
	a = testAttachment("x.csv", "x")
	a.PartIndex = -1
	if _, err := WriteQuarantined(a, false); err == nil {
		t.Error("part index -1 accepted")
	}
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if len(e.Name()) > 0 && e.Name()[0] == '.' {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestWriteQuarantinedEscapesUnprintableMetaFields(t *testing.T) {
	quarantineHome(t)
	name := "invoice\u202eosc.csv"
	path, err := WriteQuarantined(testAttachment(name, "x"), false)
	if err != nil {
		t.Fatalf("WriteQuarantined: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "3.meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(string(raw), '\u202e') || !strings.Contains(string(raw), `\u202e`) {
		t.Errorf("meta.json does not escape U+202E:\n%s", raw)
	}
	var meta struct {
		OriginalFileName string `json:"original_file_name"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.OriginalFileName != name {
		t.Errorf("original_file_name = %q, want %q", meta.OriginalFileName, name)
	}
}

func TestALeftoverDataFileOfAnyExtensionBlocksTheWrite(t *testing.T) {
	home := quarantineHome(t)
	dir := filepath.Join(home, ".qctl", "quarantine", "inbound-emails", "42")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Files of other parts, or not named as qctl names a data file, do not count.
	for _, name := range []string{"30.csv.quarantined", "3.meta.json.bak", "3.tar.gz.quarantined", "3.quarantined.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := RefuseQuarantined(42, 3); err != nil {
		t.Fatalf("RefuseQuarantined with no file of part 3: %v", err)
	}

	leftover := filepath.Join(dir, "3.xlsx.quarantined")
	if err := os.WriteFile(leftover, []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	err := RefuseQuarantined(42, 3)
	if qerrors.GetExitCode(err) != qerrors.ExitBadUsage || !strings.Contains(err.Error(), leftover) {
		t.Fatalf("RefuseQuarantined err = %v, want exit 2 naming %s", err, leftover)
	}
	if _, err := WriteQuarantined(testAttachment("x.csv", "new"), false); qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Fatalf("WriteQuarantined err = %v, want exit 2", err)
	}

	path, err := WriteQuarantined(testAttachment("x.csv", "new"), true)
	if err != nil {
		t.Fatalf("forced write: %v", err)
	}
	if _, err := os.Lstat(leftover); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("--force left %s behind: %v", leftover, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "new" {
		t.Errorf("data = %q", data)
	}
	if _, err := os.Lstat(filepath.Join(dir, "30.csv.quarantined")); err != nil {
		t.Errorf("--force removed another part's file: %v", err)
	}
}
