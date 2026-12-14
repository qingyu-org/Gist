// Package logrotate provides an io.Writer that writes to a single log file and
// rotates it when it reaches a size limit or when the calendar day changes.
// Rotated files are named "<name>-YYYYMMDD-HHMMSS<ext>" next to the active file
// and are removed once they are older than the retention period, so a
// long-running instance cannot fill the disk with logs.
package logrotate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	timestampLayout = "20060102-150405"
	dayLayout       = "2006-01-02"
)

// rotatedStampRe matches the part between the stem and the extension of a
// rotated file. Only names produced by this package are ever pruned.
var rotatedStampRe = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

// Writer is a concurrency-safe io.WriteCloser for a rotating log file. The
// zero value is not usable; call New.
type Writer struct {
	mu       sync.Mutex
	path     string
	dir      string
	stem     string
	ext      string
	maxBytes int64
	maxAge   time.Duration
	now      func() time.Time
	rename   func(oldPath, newPath string) error

	file   *os.File
	size   int64
	day    string
	closed bool
}

// New opens (or creates) the log file at path. A non-positive maxBytes
// disables size-based rotation; a non-positive maxAge keeps rotated files
// forever. Rotated files that are already older than maxAge are removed.
func New(path string, maxBytes int64, maxAge time.Duration) (*Writer, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("logrotate: empty log path")
	}

	clean := filepath.Clean(path)
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	base := filepath.Base(clean)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" || stem == base {
		stem, ext = base, ""
	}

	w := &Writer{
		path:     clean,
		dir:      dir,
		stem:     stem,
		ext:      ext,
		maxBytes: maxBytes,
		maxAge:   maxAge,
		now:      time.Now,
		rename:   os.Rename,
	}
	if err := w.openLocked(w.now()); err != nil {
		return nil, err
	}

	// A file left over from an earlier day is closed out immediately instead of
	// mixing yesterday's and today's lines in one file.
	if w.size > 0 && w.day != w.now().Format(dayLayout) {
		if err := w.rotateLocked(w.now()); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	w.pruneLocked(w.now())
	return w, nil
}

// Path returns the active log file path.
func (w *Writer) Path() string {
	return w.path
}

// Write appends p to the active file, rotating first when the write would
// exceed the size limit or when a new day has started.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return 0, os.ErrClosed
	}

	now := w.now()
	if w.file == nil {
		// A previous rotation may have failed after closing the handle. Try to
		// reopen the active file instead of writing to a nil handle.
		if err := w.openLocked(now); err != nil {
			return 0, err
		}
	}
	day := now.Format(dayLayout)
	overSize := w.maxBytes > 0 && w.size > 0 && w.size+int64(len(p)) > w.maxBytes
	if w.size > 0 && (day != w.day || overSize) {
		if err := w.rotateLocked(now); err != nil {
			return 0, err
		}
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	w.day = day
	return n, err
}

// Close releases the active file. Further writes fail with os.ErrClosed.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil
	}
	w.closed = true
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *Writer) openLocked(now time.Time) error {
	// Logs may contain request paths and user names; keep them readable only by
	// the account running the server.
	f, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = info.Size()
	w.day = now.Format(dayLayout)
	if w.size > 0 {
		// Remember which day the existing content belongs to, so a file left
		// over from an earlier day is rotated out on open or on the next write.
		w.day = info.ModTime().Format(dayLayout)
	}
	return nil
}

func (w *Writer) rotateLocked(now time.Time) error {
	if w.file != nil {
		closeErr := w.file.Close()
		w.file = nil
		if closeErr != nil {
			return w.reopenAfterFailureLocked(now, closeErr)
		}
	}

	if info, err := os.Stat(w.path); err == nil && info.Size() > 0 {
		if err := w.rename(w.path, w.nextRotatedPathLocked(now)); err != nil {
			return w.reopenAfterFailureLocked(now, err)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return w.reopenAfterFailureLocked(now, err)
	}

	if err := w.openLocked(now); err != nil {
		return err
	}
	w.pruneLocked(now)
	return nil
}

// reopenAfterFailureLocked restores the active file handle when rotation
// stops before the new file is opened. Without it a transient rename failure
// (for example an external log reader on Windows) would leave w.file nil and
// every later write would fail until the next rotation or restart.
func (w *Writer) reopenAfterFailureLocked(now time.Time, cause error) error {
	if err := w.openLocked(now); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

// nextRotatedPathLocked picks a free file name. The timestamp is fixed by now
// (testable clock); a numeric suffix keeps two rotations in the same second
// from overwriting each other.
func (w *Writer) nextRotatedPathLocked(now time.Time) string {
	stamp := now.Format(timestampLayout)
	candidate := filepath.Join(w.dir, w.stem+"-"+stamp+w.ext)
	for i := 1; ; i++ {
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
		candidate = filepath.Join(w.dir, fmt.Sprintf("%s-%s-%d%s", w.stem, stamp, i, w.ext))
	}
}

func (w *Writer) isRotatedName(name string) bool {
	if name == filepath.Base(w.path) {
		return false
	}
	if !strings.HasPrefix(name, w.stem+"-") {
		return false
	}
	rest := strings.TrimPrefix(name, w.stem+"-")
	if w.ext != "" {
		if !strings.HasSuffix(rest, w.ext) {
			return false
		}
		rest = strings.TrimSuffix(rest, w.ext)
	}
	return rotatedStampRe.MatchString(rest)
}

// pruneLocked deletes rotated files last modified before the retention
// cutoff. The active file, unrelated files, subdirectories and symlinks are
// never touched: the name pattern is checked and only regular files are
// considered.
func (w *Writer) pruneLocked(now time.Time) {
	if w.maxAge <= 0 {
		return
	}
	cutoff := now.Add(-w.maxAge)
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !w.isRotatedName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(w.dir, entry.Name()))
		}
	}
}
