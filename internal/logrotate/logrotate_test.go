package logrotate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func rotatedFiles(t *testing.T, dir, stem, ext string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var out []string
	for _, e := range entries {
		name := e.Name()
		if name == stem+ext {
			continue
		}
		if strings.HasPrefix(name, stem+"-") && strings.HasSuffix(name, ext) {
			out = append(out, name)
		}
	}
	return out
}

func TestWriterRotatesBySize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	w, err := New(path, 10, 0)
	require.NoError(t, err)
	defer w.Close()

	_, err = w.Write([]byte("first log\n"))
	require.NoError(t, err)
	_, err = w.Write([]byte("abcdefgh\n"))
	require.NoError(t, err)

	logs := rotatedFiles(t, dir, "app", ".log")
	require.Len(t, logs, 1)

	rotated, err := os.ReadFile(filepath.Join(dir, logs[0]))
	require.NoError(t, err)
	require.Equal(t, "first log\n", string(rotated))

	active, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "abcdefgh\n", string(active))
}

func TestWriterRotatesOnDayChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	now := time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC)
	w, err := New(path, 0, 0)
	require.NoError(t, err)
	defer w.Close()
	w.now = func() time.Time { return now }

	_, err = w.Write([]byte("day one\n"))
	require.NoError(t, err)

	now = time.Date(2026, 1, 3, 0, 0, 30, 0, time.UTC)
	_, err = w.Write([]byte("day two\n"))
	require.NoError(t, err)

	logs := rotatedFiles(t, dir, "app", ".log")
	require.Len(t, logs, 1)
	require.Contains(t, logs[0], "20260103-000030")

	active, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "day two\n", string(active))

	rotated, err := os.ReadFile(filepath.Join(dir, logs[0]))
	require.NoError(t, err)
	require.Equal(t, "day one\n", string(rotated))
}

func TestWriterPrunesOldRotatedFilesOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	now := time.Now()

	write := func(name string, mtime time.Time) {
		full := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(full, []byte("old\n"), 0644))
		require.NoError(t, os.Chtimes(full, mtime, mtime))
	}

	old := now.Add(-40 * 24 * time.Hour)
	recent := now.Add(-2 * 24 * time.Hour)
	write("app-20260401-120000.log", old)
	write("app-20260530-120000.log", recent)
	write("app-20260401-120000-1.log", old)
	// Look-alikes that must never be deleted.
	write("other-20260401-120000.log", old)
	write("app-notes.log", old)
	write("app-20260401-120000.txt", old)
	// The active file keeps its content even when its mtime is old.
	write("app.log", old)

	w, err := New(path, 0, 7*24*time.Hour)
	require.NoError(t, err)
	w.now = func() time.Time { return now }
	defer w.Close()
	w.mu.Lock()
	w.pruneLocked(now)
	w.mu.Unlock()

	_, err = os.Stat(filepath.Join(dir, "app-20260401-120000.log"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(filepath.Join(dir, "app-20260401-120000-1.log"))
	require.ErrorIs(t, err, os.ErrNotExist)

	for _, keep := range []string{
		"app-20260530-120000.log",
		"other-20260401-120000.log",
		"app-notes.log",
		"app-20260401-120000.txt",
		"app.log",
	} {
		_, err := os.Stat(filepath.Join(dir, keep))
		require.NoErrorf(t, err, "expected %s to be kept", keep)
	}
}

func TestWriterRotatesLegacyFileFromPreviousDay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	require.NoError(t, os.WriteFile(path, []byte("yesterday\n"), 0644))
	yesterday := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(path, yesterday, yesterday))

	w, err := New(path, 0, 0)
	require.NoError(t, err)
	defer w.Close()

	_, err = w.Write([]byte("today\n"))
	require.NoError(t, err)

	logs := rotatedFiles(t, dir, "app", ".log")
	require.Len(t, logs, 1)
	active, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "today\n", string(active))
}

func TestWriterCloseAndEmptyPath(t *testing.T) {
	_, err := New("  ", 1, 0)
	require.Error(t, err)

	dir := t.TempDir()
	w, err := New(filepath.Join(dir, "app.log"), 0, 0)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	_, err = w.Write([]byte("x"))
	require.ErrorIs(t, err, os.ErrClosed)
	require.NoError(t, w.Close())
}

func TestWriterRecoversAfterTransientRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	w, err := New(path, 10, 0)
	require.NoError(t, err)
	defer w.Close()

	_, err = w.Write([]byte(strings.Repeat("a", 9)))
	require.NoError(t, err)

	// Simulate a reader holding the file so renaming fails on this rotation,
	// as can happen briefly on Windows.
	w.mu.Lock()
	w.rename = func(string, string) error { return errors.New("file is in use") }
	w.mu.Unlock()
	_, err = w.Write([]byte("abc"))
	require.Error(t, err)
	rotated := rotatedFiles(t, dir, "app", ".log")
	require.Empty(t, rotated)

	// Once the rename blocker is gone, a small write that does not trigger a
	// rotation must still reach the active file rather than failing on a nil
	// handle.
	w.mu.Lock()
	w.rename = os.Rename
	w.mu.Unlock()
	_, err = w.Write([]byte("x"))
	require.NoError(t, err)
	active, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("a", 9)+"x", string(active))

	// The next over-size write rotates normally again.
	_, err = w.Write([]byte("y"))
	require.NoError(t, err)
	rotated = rotatedFiles(t, dir, "app", ".log")
	require.Len(t, rotated, 1)
	archived, err := os.ReadFile(filepath.Join(dir, rotated[0]))
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("a", 9)+"x", string(archived))
	active, err = os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "y", string(active))
}

func TestWriterReopensMissingHandle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	w, err := New(path, 0, 0)
	require.NoError(t, err)
	defer w.Close()

	_, err = w.Write([]byte("a"))
	require.NoError(t, err)

	// Leave the writer without an active handle (for example a rotation that
	// failed to open the replacement file).
	w.mu.Lock()
	require.NoError(t, w.file.Close())
	w.file = nil
	w.mu.Unlock()

	_, err = w.Write([]byte("b"))
	require.NoError(t, err)
	active, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "ab", string(active))
}
