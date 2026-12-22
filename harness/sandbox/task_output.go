package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// runeRest is the most bytes of a rune that follow its first one.
const runeRest = utf8.UTFMax - 1

var (
	// errOutputGone is returned for a task whose log was removed.
	errOutputGone = models.ErrorOf(models.ErrorCode(contract.CodeOutputGone), "sandbox: the output of the task is gone")
	// errNoOutput is returned for a task of an Executor that is no
	// TaskOutputReader.
	errNoOutput = &models.RuntimeError{Code: contract.CodeOutputUnavailable, NotRun: true, Message: "sandbox: this execution backend does not give the output of a task"}
)

// TaskOutput reads what the background task id wrote, from the byte from on,
// or from as far back from the end as a negative from says, and at most limit
// bytes of it. The text holds whole runes, and U+FFFD for each byte that is
// not UTF-8.
func (s *Sandbox) TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error) {
	// The state is read before the output, so the output of an ended task is whole.
	tasks := s.Tasks()
	at := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == id })
	if at < 0 {
		return contract.TaskOutput{}, fmt.Errorf("%w: %s", errUnknownTask, id)
	}
	from = max(from, math.MinInt64+runeRest)
	lead := from - runeRest
	if from >= 0 {
		lead = max(0, lead)
	}
	read, err := s.readTask(ctx, tasks[at], lead, limit+2*runeRest)
	if errors.Is(err, fs.ErrNotExist) {
		return contract.TaskOutput{}, fmt.Errorf("%w: %s", errOutputGone, id)
	}
	if err != nil {
		return contract.TaskOutput{}, fmt.Errorf("sandbox: read the output of %s: %w", id, err)
	}
	out := read.text(from, limit, tasks[at].Running)
	out.Running, out.ExitCode = tasks[at].Running, tasks[at].ExitCode
	return out, nil
}

// readTask reads bytes of a listed task's output, where it was written.
func (s *Sandbox) readTask(ctx context.Context, t Task, from int64, limit int) (TaskBytes, error) {
	if _, ok := s.cfg.Executor.(BackgroundExecutor); !ok {
		return readLog(t.Log, from, limit)
	}
	reader, ok := s.cfg.Executor.(TaskOutputReader)
	if !ok {
		return TaskBytes{}, errNoOutput
	}
	return reader.ReadTaskOutput(ctx, t.ID, from, limit)
}

// readLog reads bytes of the log at path as TaskOutputReader does.
func readLog(path string, from int64, limit int) (TaskBytes, error) {
	// [SECURITY] a log that was replaced by a link must not show the file behind it.
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return TaskBytes{}, errors.Join(fs.ErrNotExist, err)
	}
	f, err := os.Open(path)
	if err != nil {
		return TaskBytes{}, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return TaskBytes{}, err
	}
	size := info.Size()
	if from < 0 {
		from += size
	}
	from = min(max(0, from), size)
	data, err := io.ReadAll(io.NewSectionReader(f, from, min(int64(limit), size-from)))
	return TaskBytes{Data: data, From: from, Size: size}, err
}

// text is the output of the range that from and limit ask for, out of bytes
// that reach runeRest further on both sides. A rune that is cut where the
// output ends so far is left out while the task runs.
func (b TaskBytes) text(from int64, limit int, running bool) contract.TaskOutput {
	if from < 0 {
		from = max(0, from+b.Size)
	}
	if from >= b.Size {
		return contract.TaskOutput{From: b.Size, Next: b.Size, Size: b.Size}
	}
	asked := int(min(max(0, from-b.From), int64(len(b.Data))))
	end := min(asked+limit, len(b.Data))
	start := asked + restOfRune(b.Data, asked)
	partial := running || b.From+int64(len(b.Data)) < b.Size
	var text strings.Builder
	next := start
	for next < end {
		rest := b.Data[next:]
		if partial && !utf8.FullRune(rest) {
			break
		}
		r, size := utf8.DecodeRune(rest)
		if next+size > end {
			break
		}
		text.WriteRune(r)
		next += size
	}
	return contract.TaskOutput{Text: text.String(), From: b.From + int64(start), Next: b.From + int64(next), Size: b.Size}
}

// restOfRune is how many bytes of data from at on belong to a rune that starts
// before at.
func restOfRune(data []byte, at int) int {
	for back := 1; back <= min(runeRest, at); back++ {
		rest := data[at-back:]
		if !utf8.RuneStart(rest[0]) {
			continue
		}
		if !utf8.FullRune(rest) {
			return len(data) - at
		}
		_, size := utf8.DecodeRune(rest)
		return max(0, size-back)
	}
	return 0
}
