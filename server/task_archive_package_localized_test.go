package server

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression guard keeping the archive-package delete-staging error message of
// task_archive_package.go English-only. The English judgment reuses
// assertEnglishError (no Hangul, no Han) from F3a. Reverting this literal to
// Korean or Chinese fails this test.
//
// Call-graph verdict (see the errArchiveStagedAndOriginalCoexist constant
// comment): the background archive worker runOneTaskArchiveJob
// (task_archives.go:102) stores this error into the task_archives.error column
// via FailTaskArchiveJob, and TaskArchivesPanel in tasks/page.tsx renders it
// directly as {archive.error} — it is purely user-facing (zero actool/planner
// feedback). Sibling errors on the same propagation path (archiveTask,
// validateArchivePath) are already English, so this translation stays
// consistent with them.
//
// stageTaskArchivePackageDelete is a pure file function that never touches the
// DB, so this host can create the original file and the delete-staging file
// (.deleting-N) side by side and drive the real contradiction branch without a
// database.
func TestTaskArchiveStagedAndOriginalCoexistErrorLocalized(t *testing.T) {
	dataDir := t.TempDir()
	archivePath := taskArchivePath(dataDir, 21, "42")
	if err := os.MkdirAll(filepath.Dir(archivePath), archiveDirMode); err != nil {
		t.Fatal(err)
	}
	// Create the contradictory state where both the original archive package
	// and the delete-staging file exist.
	if err := os.WriteFile(archivePath, []byte("original"), archiveFileMode); err != nil {
		t.Fatal(err)
	}
	staged := archivePath + ".deleting-21"
	if err := os.WriteFile(staged, []byte("archive"), archiveFileMode); err != nil {
		t.Fatal(err)
	}
	_, moved, err := stageTaskArchivePackageDelete(archivePath, 21)
	if err == nil {
		t.Fatalf("coexisting original and delete-staging files must return an error (moved=%v)", moved)
	}
	if moved {
		t.Fatal("moved must not be true in the coexistence contradiction state")
	}
	assertEnglishError(t, "staged_and_original_coexist", err.Error())
}
