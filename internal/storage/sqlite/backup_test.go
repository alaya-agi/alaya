package sqlite

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/backup"
	"github.com/alaya-agi/alaya/migrations"
)

func newBackupTestSource(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "source.db")
	db, err := Open(ctx, Options{Path: dbPath, BusyTimeout: 5 * time.Second, Create: true})
	if err != nil {
		t.Fatalf("open source db: %v", err)
	}
	if _, err := Apply(ctx, db, migrations.FS, nil); err != nil {
		_ = db.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	src := filepath.Join(dir, "source-backup.db")
	if err := NewBackupEngine(db, 5*time.Second, migrations.FS).BackupTo(ctx, src); err != nil {
		_ = db.Close()
		t.Fatalf("backup source db: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close source db: %v", err)
	}
	return src
}

func assertNoStagedRestores(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".alaya-restore-") {
			t.Errorf("staged restore file left behind: %s", entry.Name())
		}
	}
}

func TestInstallExclusiveWithLinkErrors(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "staged.db")
	target := filepath.Join(dir, "target.db")
	if err := os.WriteFile(staged, []byte("staged-bytes"), 0o600); err != nil {
		t.Fatalf("write staged: %v", err)
	}
	if err := os.WriteFile(target, []byte("existing-bytes"), 0o600); err != nil {
		t.Fatalf("write target: %v", err)
	}

	// An existing target is reported as ErrTargetExists and never overwritten.
	if err := installExclusiveWithLink(os.Link, staged, target); !errors.Is(err, backup.ErrTargetExists) {
		t.Fatalf("install over existing target error = %v, want ErrTargetExists", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "existing-bytes" {
		t.Errorf("existing target = %q, err = %v; want unchanged", got, err)
	}
	if _, err := os.Stat(staged); err != nil {
		t.Errorf("staged file removed on failed install: %v", err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatalf("remove target: %v", err)
	}

	// An existing-destination error from the link operation maps to
	// ErrTargetExists (never a fallback install).
	if err := installExclusiveWithLink(func(string, string) error { return fs.ErrExist }, staged, target); !errors.Is(err, backup.ErrTargetExists) {
		t.Errorf("link ErrExist error = %v, want ErrTargetExists", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("target created after ErrExist: %v", err)
	}

	// Any other failure is an explicit unsupported error and creates nothing;
	// there is no rename fallback.
	unsupported := errors.New("hard links not supported")
	err := installExclusiveWithLink(func(string, string) error { return unsupported }, staged, target)
	if !errors.Is(err, backup.ErrExclusiveInstallUnsupported) {
		t.Fatalf("unsupported link error = %v, want ErrExclusiveInstallUnsupported", err)
	}
	if !errors.Is(err, unsupported) {
		t.Errorf("unsupported link error lost its cause: %v", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("target created after unsupported link: %v", err)
	}

	// The explicit link installs the staged file when the target is free.
	if err := installExclusiveWithLink(os.Link, staged, target); err != nil {
		t.Fatalf("link to fresh target: %v", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "staged-bytes" {
		t.Errorf("installed target = %q, err = %v", got, err)
	}
}

func TestRestoreFileUnsupportedExclusiveInstall(t *testing.T) {
	ctx := context.Background()
	source := newBackupTestSource(t)
	targetDir := filepath.Join(t.TempDir(), "data")
	target := filepath.Join(targetDir, "alaya.db")
	engine := &BackupEngine{
		busyTimeout: 5 * time.Second,
		migrations:  migrations.FS,
		linkFile: func(string, string) error {
			return errors.New("hard links not supported")
		},
	}
	_, err := engine.RestoreFile(ctx, source, target, false)
	if !errors.Is(err, backup.ErrExclusiveInstallUnsupported) {
		t.Fatalf("RestoreFile error = %v, want ErrExclusiveInstallUnsupported", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("target exists after failed exclusive install: %v", err)
	}
	assertNoStagedRestores(t, targetDir)
}

func TestRestoreFileRejectsOrphanSidecar(t *testing.T) {
	ctx := context.Background()
	source := newBackupTestSource(t)
	targetDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatalf("mkdir target dir: %v", err)
	}
	target := filepath.Join(targetDir, "alaya.db")
	orphan := target + "-wal"
	if err := os.WriteFile(orphan, []byte("stale-wal"), 0o600); err != nil {
		t.Fatalf("write orphan sidecar: %v", err)
	}
	engine := NewBackupEngine(nil, 5*time.Second, migrations.FS)
	_, err := engine.RestoreFile(ctx, source, target, false)
	if err == nil || !strings.Contains(err.Error(), "stale sidecar") {
		t.Fatalf("RestoreFile error = %v, want stale sidecar error", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("target created despite orphan sidecar: %v", err)
	}
	if got, err := os.ReadFile(orphan); err != nil || string(got) != "stale-wal" {
		t.Errorf("orphan sidecar was modified: %q, err = %v", got, err)
	}
	assertNoStagedRestores(t, targetDir)
}

func TestRestoreReplaceWhileTargetOpen(t *testing.T) {
	ctx := context.Background()
	source := newBackupTestSource(t)
	targetDir := filepath.Join(t.TempDir(), "data")
	target := filepath.Join(targetDir, "alaya.db")
	engine := NewBackupEngine(nil, 5*time.Second, migrations.FS)
	if _, err := engine.RestoreFile(ctx, source, target, false); err != nil {
		t.Fatalf("initial restore: %v", err)
	}

	// Another connection, like another ALAYA process, keeps the target open.
	openDB, err := Open(ctx, Options{Path: target, BusyTimeout: 5 * time.Second, Create: false})
	if err != nil {
		t.Fatalf("open restored target: %v", err)
	}
	defer func() { _ = openDB.Close() }()

	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target before replace: %v", err)
	}
	_, restoreErr := engine.RestoreFile(ctx, source, target, true)
	t.Logf("replace with target open: err = %v", restoreErr)

	if restoreErr != nil {
		// Platforms that refuse to replace an open target must leave the old
		// database untouched and usable through the existing handle.
		after, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target after failed replace: %v", err)
		}
		if !bytes.Equal(before, after) {
			t.Error("failed replace modified the existing target database")
		}
		assertNoStagedRestores(t, targetDir)
		status, err := Status(ctx, openDB, migrations.FS)
		if err != nil || status.CurrentVersion != 3 {
			t.Errorf("existing handle unusable after failed replace: status = %+v, err = %v", status, err)
		}
		return
	}

	// Platforms that allow replacing an open file are a documented maintenance
	// hazard: the installed file must still be a complete verified database.
	info, err := NewBackupEngine(nil, 5*time.Second, migrations.FS).VerifyFile(ctx, target)
	if err != nil {
		t.Fatalf("verify target after open replace: %v", err)
	}
	if info.SchemaVersion != 3 || info.LatestVersion != 3 || info.PendingMigrations != 0 {
		t.Errorf("installed target after open replace = %+v", info)
	}
	assertNoStagedRestores(t, targetDir)
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("read %s: %v", path, err)
		return
	}
	if string(got) != want {
		t.Errorf("content of %s = %q, want %q", path, got, want)
	}
}

func TestRestoreFileNoReplacePreservesTargetAndSidecars(t *testing.T) {
	ctx := context.Background()
	source := newBackupTestSource(t)

	t.Run("existing target and sidecars", func(t *testing.T) {
		targetDir := t.TempDir()
		target := filepath.Join(targetDir, "alaya.db")
		markers := map[string]string{
			target:              "existing-target-bytes",
			target + "-wal":     "existing-wal",
			target + "-shm":     "existing-shm",
			target + "-journal": "existing-journal",
		}
		for path, content := range markers {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("write %s: %v", path, err)
			}
		}
		engine := NewBackupEngine(nil, 5*time.Second, migrations.FS)
		_, err := engine.RestoreFile(ctx, source, target, false)
		if !errors.Is(err, backup.ErrTargetExists) {
			t.Fatalf("RestoreFile(replace=false) error = %v, want ErrTargetExists", err)
		}
		for path, content := range markers {
			assertFileContent(t, path, content)
		}
		assertNoStagedRestores(t, targetDir)
	})

	t.Run("concurrent target creation and sidecars", func(t *testing.T) {
		targetDir := filepath.Join(t.TempDir(), "data")
		target := filepath.Join(targetDir, "alaya.db")
		markers := map[string]string{
			target:              "concurrently-created-target",
			target + "-wal":     "concurrent-wal",
			target + "-shm":     "concurrent-shm",
			target + "-journal": "concurrent-journal",
		}
		engine := &BackupEngine{
			busyTimeout: 5 * time.Second,
			migrations:  migrations.FS,
			linkFile: func(oldname, newname string) error {
				if newname != target {
					t.Fatalf("link destination = %q, want %q", newname, target)
				}
				if _, err := os.Stat(oldname); err != nil {
					t.Fatalf("staged file missing during link: %v", err)
				}
				for path, content := range markers {
					if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
						t.Fatalf("simulate concurrent creation of %s: %v", path, err)
					}
				}
				return fs.ErrExist
			},
		}
		_, err := engine.RestoreFile(ctx, source, target, false)
		if !errors.Is(err, backup.ErrTargetExists) {
			t.Fatalf("RestoreFile concurrent target error = %v, want ErrTargetExists", err)
		}
		// No rename fallback: target and sidecars are exactly what the
		// concurrent creator wrote, and the staged file was cleaned up.
		for path, content := range markers {
			assertFileContent(t, path, content)
		}
		assertNoStagedRestores(t, targetDir)
	})

	t.Run("unsupported link with concurrent target and sidecars", func(t *testing.T) {
		targetDir := filepath.Join(t.TempDir(), "data")
		target := filepath.Join(targetDir, "alaya.db")
		markers := map[string]string{
			target:          "concurrent-target-unsupported",
			target + "-wal": "unsupported-wal",
		}
		unsupported := errors.New("hard links not supported")
		engine := &BackupEngine{
			busyTimeout: 5 * time.Second,
			migrations:  migrations.FS,
			linkFile: func(string, string) error {
				for path, content := range markers {
					if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
						t.Fatalf("simulate concurrent creation of %s: %v", path, err)
					}
				}
				return unsupported
			},
		}
		_, err := engine.RestoreFile(ctx, source, target, false)
		if !errors.Is(err, backup.ErrExclusiveInstallUnsupported) || !errors.Is(err, unsupported) {
			t.Fatalf("RestoreFile unsupported link error = %v, want ErrExclusiveInstallUnsupported wrapping cause", err)
		}
		for path, content := range markers {
			assertFileContent(t, path, content)
		}
		assertNoStagedRestores(t, targetDir)
	})
}

func TestRestoreFileReplaceInstallsAndRemovesStaleSidecars(t *testing.T) {
	ctx := context.Background()
	source := newBackupTestSource(t)
	targetDir := filepath.Join(t.TempDir(), "data")
	target := filepath.Join(targetDir, "alaya.db")
	engine := NewBackupEngine(nil, 5*time.Second, migrations.FS)
	if _, err := engine.RestoreFile(ctx, source, target, false); err != nil {
		t.Fatalf("initial restore: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.WriteFile(target+suffix, []byte("stale"+suffix), 0o600); err != nil {
			t.Fatalf("write stale sidecar %s: %v", suffix, err)
		}
	}
	res, err := engine.RestoreFile(ctx, source, target, true)
	if err != nil {
		t.Fatalf("replace restore: %v", err)
	}
	if !res.Replaced {
		t.Error("Replaced = false for existing target replaced with --replace")
	}
	// Stale sidecars of the previous database are removed only after the
	// successful installation.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(target + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stale sidecar %s still present after replace: %v", suffix, err)
		}
	}
	info, err := engine.VerifyFile(ctx, target)
	if err != nil {
		t.Fatalf("verify replaced target: %v", err)
	}
	if info.SchemaVersion != 3 || info.LatestVersion != 3 || info.PendingMigrations != 0 {
		t.Errorf("replaced target info = %+v", info)
	}
	assertNoStagedRestores(t, targetDir)
}

func TestRestoreFileReplaceAbsentTargetUsesExclusiveInstall(t *testing.T) {
	ctx := context.Background()
	source := newBackupTestSource(t)
	targetDir := filepath.Join(t.TempDir(), "data")
	target := filepath.Join(targetDir, "alaya.db")
	markers := map[string]string{
		target:          "concurrent-target-replace-absent",
		target + "-wal": "replace-absent-wal",
	}
	engine := &BackupEngine{
		busyTimeout: 5 * time.Second,
		migrations:  migrations.FS,
		linkFile: func(string, string) error {
			for path, content := range markers {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatalf("simulate concurrent creation of %s: %v", path, err)
				}
			}
			return fs.ErrExist
		},
	}
	_, err := engine.RestoreFile(ctx, source, target, true)
	if !errors.Is(err, backup.ErrTargetExists) {
		t.Fatalf("RestoreFile(replace=true, target absent at start) error = %v, want ErrTargetExists", err)
	}
	for path, content := range markers {
		assertFileContent(t, path, content)
	}
	assertNoStagedRestores(t, targetDir)
}
