package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// maxMessageBody is the largest body of a request that carries a message,
	// whose files are in base64.
	maxMessageBody = 64 << 20
	// keptDirMode and keptFileMode are the modes of the files a message
	// carried: the person's own, as the Record is.
	keptDirMode  = 0o700
	keptFileMode = 0o600
	// keptNameBytes is how much of a file's hash names it.
	keptNameBytes = 8
)

// keptEndings are the endings of the files a message may carry, by the type
// their first bytes tell. A file of another type has none.
var keptEndings = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "application/pdf": ".pdf",
}

// attach returns the message of text and the files handed over with it: a
// file the request carried is kept on disk, and each gets its path and note.
func (h *Harness) attach(id string, f facts, text string, files []contract.Attachment) (string, error) {
	out := make([]contract.Attachment, 0, len(files))
	for _, file := range files {
		if len(file.Data) > 0 {
			kept, err := h.keep(f.filesOf(id), file.Data)
			if err != nil {
				return "", err
			}
			file.Path, file.Data = kept, nil
		}
		// [CONTRACT] a path of two lines, or a label of another form, could not be read back from the message.
		if !file.Valid() || !filepath.IsAbs(file.Path) {
			return "", models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: cannot attach %q at %q", file.Label, file.Path))
		}
		note, err := h.noteOf(file.Path)
		if err != nil {
			return "", err
		}
		file.Note = note
		out = append(out, file)
	}
	return contract.JoinAttachments(text, out), nil
}

// noteOf says what the file at path is. A file that is gone is refused, so
// the person hears of it before the model does.
func (h *Harness) noteOf(path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		reason := err.Error()
		if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
			reason = pathErr.Err.Error()
		}
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: cannot attach "+path+": "+reason)
	}
	if h.cfg.DescribeFile == nil {
		return "file", nil
	}
	return h.cfg.DescribeFile(path), nil
}

// keep writes data into a folder of the kept files and returns its path. The
// name is made from the data, so a message that is sent again after a refusal
// leaves one file.
func (h *Harness) keep(folder string, data []byte) (string, error) {
	if h.cfg.FilesDir == "" {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon keeps no files")
	}
	dir := filepath.Join(h.cfg.FilesDir, folder)
	if err := os.MkdirAll(dir, keptDirMode); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(dir, hex.EncodeToString(sum[:keptNameBytes])+keptEndings[http.DetectContentType(data)])
	if err := os.WriteFile(path, data, keptFileMode); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	return path, nil
}

// sweepFiles removes the folders of kept files that no Session uses. A fork
// uses the folder of the Session it was made from, whose messages it copied.
func (h *Harness) sweepFiles(ctx context.Context) {
	if h.cfg.FilesDir == "" {
		return
	}
	// [DATA-LOSS] the folders are read before the Sessions: a folder made later may belong to a Session the list does not have.
	folders, err := os.ReadDir(h.cfg.FilesDir)
	if err != nil || len(folders) == 0 {
		return
	}
	used, err := h.filesInUse(ctx)
	if err != nil {
		// [DATA-LOSS] a list that is not whole would take a Session's files; the next deletion sweeps again.
		log.Printf("harness: list the sessions whose files are kept: %v", err)
		return
	}
	for _, folder := range folders {
		if used[folder.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(h.cfg.FilesDir, folder.Name())); err != nil {
			log.Printf("harness: remove the files of a deleted session: %v", err)
		}
	}
}

// withoutMarks is text without the marks of its files, or with their labels
// alone when it holds nothing else.
func withoutMarks(text string) string {
	if !contract.AttachmentMark.MatchString(text) {
		return text
	}
	lines := strings.Split(contract.AttachmentMark.ReplaceAllString(text, " "), "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	if words := strings.TrimSpace(strings.Join(lines, "\n")); words != "" {
		return words
	}
	return contract.AttachmentMark.ReplaceAllString(text, "$1")
}
