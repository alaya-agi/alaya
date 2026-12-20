package backup_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alaya-agi/alaya/internal/application/backup"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/task"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/alaya-agi/alaya/migrations"
)

const testBusyTimeout = 5 * time.Second

type dataEnv struct {
	t         *testing.T
	dataDir   string
	dbPath    string
	backupDir string
	db        *sql.DB
	store     *sqlite.LifecycleStore
	ingest    *lifecycle.IngestionService
	query     *lifecycle.QueryService
	service   *backup.Service
}

func openSQLite(t *testing.T, path string, create bool) *sql.DB {
	t.Helper()
	db, err := sqlite.Open(context.Background(), sqlite.Options{
		Path:        path,
		BusyTimeout: testBusyTimeout,
		Create:      create,
	})
	if err != nil {
		t.Fatalf("sqlite.Open(%s, create=%v): %v", path, create, err)
	}
	return db
}

func newDataEnv(t *testing.T, fsys fs.FS) *dataEnv {
	t.Helper()
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	dbPath := filepath.Join(dataDir, "alaya.db")

	db := openSQLite(t, dbPath, true)
	if _, err := sqlite.Apply(ctx, db, fsys, nil); err != nil {
		_ = db.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initialized db: %v", err)
	}

	env := &dataEnv{
		t:         t,
		dataDir:   dataDir,
		dbPath:    dbPath,
		backupDir: filepath.Join(dataDir, "backups"),
	}
	env.open(fsys)
	t.Cleanup(env.close)
	return env
}

func (e *dataEnv) open(fsys fs.FS) {
	e.t.Helper()
	if e.db != nil {
		return
	}
	db := openSQLite(e.t, e.dbPath, false)
	e.db = db
	e.store = sqlite.NewLifecycleStore(db)
	e.ingest = lifecycle.NewIngestionService(e.store, nil, lifecycle.IngestionOptions{})
	e.query = lifecycle.NewQueryService(e.store)
	engine := sqlite.NewBackupEngine(db, testBusyTimeout, fsys)
	e.service = backup.NewService(engine, e.backupDir, e.dbPath)
}

func (e *dataEnv) close() {
	if e.db != nil {
		_ = e.db.Close()
		e.db = nil
	}
}

func (e *dataEnv) ingestEvent(evt event.LifecycleEvent) lifecycle.IngestResult {
	e.t.Helper()
	res, err := e.ingest.Ingest(context.Background(), evt)
	if err != nil {
		e.t.Fatalf("ingest %s: %v", evt.EventType, err)
	}
	return res
}

func (e *dataEnv) seed() {
	e.t.Helper()
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	start := event.LifecycleEvent{
		Source:     event.EventSource{Provider: "claude-code", Adapter: "jsonl"},
		AgentID:    "agent-1",
		SessionID:  "session-1",
		EventType:  event.EventSessionStarted,
		OccurredAt: base,
		Payload:    []byte(`{}`),
	}
	e.ingestEvent(start)
	taskStart := event.LifecycleEvent{
		Source:     event.EventSource{Provider: "claude-code", Adapter: "jsonl"},
		AgentID:    "agent-1",
		SessionID:  "session-1",
		EventType:  event.EventTaskStarted,
		OccurredAt: base.Add(time.Minute),
		Payload:    []byte(`{"title":"Original task"}`),
	}
	e.ingestEvent(taskStart)
	prompt := event.LifecycleEvent{
		Source:     event.EventSource{Provider: "claude-code", Adapter: "jsonl"},
		AgentID:    "agent-1",
		SessionID:  "session-1",
		EventType:  event.EventPromptSubmitted,
		OccurredAt: base.Add(2 * time.Minute),
		Payload:    []byte(`{"prompt":"hello"}`),
	}
	e.ingestEvent(prompt)
}

func (e *dataEnv) listEvents() []event.LifecycleEvent {
	e.t.Helper()
	items, err := e.query.ListEvents(context.Background(), lifecycle.EventFilter{Limit: 1000})
	if err != nil {
		e.t.Fatalf("list events: %v", err)
	}
	return items
}

func (e *dataEnv) listTasks() []task.Task {
	e.t.Helper()
	items, err := e.query.ListTasks(context.Background(), lifecycle.TaskFilter{Limit: 1000})
	if err != nil {
		e.t.Fatalf("list tasks: %v", err)
	}
	return items
}

func overlayFS(t *testing.T, extra map[string]string) fs.FS {
	t.Helper()
	m := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}
	for _, entry := range entries {
		data, err := fs.ReadFile(migrations.FS, entry.Name())
		if err != nil {
			t.Fatalf("read migration %s: %v", entry.Name(), err)
		}
		m[entry.Name()] = &fstest.MapFile{Data: data}
	}
	for name, body := range extra {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s not to exist, stat err = %v", path, err)
	}
}

func assertNoStagedFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".alaya-restore-") {
			t.Errorf("staged restore file left behind: %s", entry.Name())
		}
	}
}

func TestCreateBackupProducesVerifiedSingleFile(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()

	created, err := env.service.Create(ctx)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if filepath.Dir(created.Path) != env.backupDir {
		t.Errorf("backup dir = %s, want %s", filepath.Dir(created.Path), env.backupDir)
	}
	base := filepath.Base(created.Path)
	if !strings.HasPrefix(base, "alaya-") || !strings.HasSuffix(base, ".db") {
		t.Errorf("backup file name = %q", base)
	}
	if created.Info.SchemaVersion != 3 || created.Info.LatestVersion != 3 || created.Info.PendingMigrations != 0 {
		t.Errorf("backup info = %+v", created.Info)
	}
	if created.Info.SizeBytes <= 0 {
		t.Errorf("backup size = %d", created.Info.SizeBytes)
	}

	// The snapshot is a single rollback-journal SQLite file (header bytes 18
	// and 19 are 1), not a WAL database with sidecar files.
	f, err := os.Open(created.Path)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	header := make([]byte, 100)
	n, err := f.Read(header)
	_ = f.Close()
	if err != nil || n < 20 {
		t.Fatalf("read backup header: n=%d err=%v", n, err)
	}
	if string(header[:16]) != "SQLite format 3\x00" {
		t.Errorf("backup header magic = %q", header[:16])
	}
	if header[18] != 1 || header[19] != 1 {
		t.Errorf("backup journal mode bytes = %d/%d, want 1/1 (rollback journal)", header[18], header[19])
	}
	mustNotExist(t, created.Path+"-wal")
	mustNotExist(t, created.Path+"-shm")

	// Independent read-only verification agrees with the service result.
	verifier := sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS)
	info, err := verifier.VerifyFile(ctx, created.Path)
	if err != nil {
		t.Fatalf("VerifyFile: %v", err)
	}
	if info.SchemaVersion != 3 || info.LatestVersion != 3 || info.PendingMigrations != 0 || info.SizeBytes != created.Info.SizeBytes {
		t.Errorf("verified info = %+v", info)
	}

	// A second backup uses a distinct file name and succeeds.
	second, err := env.service.Create(ctx)
	if err != nil {
		t.Fatalf("second Create: %v", err)
	}
	if second.Path == created.Path {
		t.Error("second backup reused the first path")
	}

	// BackupTo never overwrites an existing file.
	if err := sqlite.NewBackupEngine(env.db, testBusyTimeout, migrations.FS).BackupTo(ctx, created.Path); err == nil {
		t.Error("BackupTo overwrote an existing backup file")
	}
	// BackupTo requires an open database handle.
	if err := verifier.BackupTo(ctx, filepath.Join(env.backupDir, "unused.db")); err == nil {
		t.Error("BackupTo succeeded without an open database")
	}
}

func TestRestoreRequiresExplicitReplaceAndRestoresData(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()
	created, err := env.service.Create(ctx)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	before := len(env.listEvents())
	if before != 3 {
		t.Fatalf("seed events = %d, want 3", before)
	}

	// Diverge the live database after the backup.
	base := time.Date(2026, 2, 1, 10, 10, 0, 0, time.UTC)
	env.ingestEvent(event.LifecycleEvent{
		Source: event.EventSource{Provider: "claude-code", Adapter: "jsonl"}, AgentID: "agent-1",
		SessionID: "session-1", EventType: event.EventPromptSubmitted, OccurredAt: base,
		Payload: []byte(`{"prompt":"after backup"}`),
	})
	env.ingestEvent(event.LifecycleEvent{
		Source: event.EventSource{Provider: "claude-code", Adapter: "jsonl"}, AgentID: "agent-1",
		SessionID: "session-1", EventType: event.EventTaskCompleted, OccurredAt: base.Add(time.Minute),
		Payload: []byte(`{}`),
	})
	if got := len(env.listEvents()); got != before+2 {
		t.Fatalf("live events after divergence = %d, want %d", got, before+2)
	}
	if got := env.listTasks(); len(got) != 1 || got[0].Status != task.StatusCompleted {
		t.Fatalf("live task after divergence = %+v", got)
	}
	env.close()

	// Restore without --replace must refuse and leave the live database intact.
	if _, err := env.service.Restore(ctx, created.Path, false); !errors.Is(err, backup.ErrTargetExists) {
		t.Fatalf("Restore(replace=false) error = %v, want ErrTargetExists", err)
	}
	env.open(migrations.FS)
	if got := len(env.listEvents()); got != before+2 {
		t.Errorf("refused restore changed live database: %d events", got)
	}
	if got := env.listTasks(); len(got) != 1 || got[0].Status != task.StatusCompleted {
		t.Errorf("refused restore changed live task: %+v", got)
	}
	env.close()
	assertNoStagedFiles(t, env.dataDir)

	// Restore with replace=true installs the snapshot and verifies it.
	res, err := env.service.Restore(ctx, created.Path, true)
	if err != nil {
		t.Fatalf("Restore(replace=true): %v", err)
	}
	if !res.Replaced {
		t.Error("Replaced = false for an existing target")
	}
	if res.Database.SchemaVersion != 3 || res.Database.PendingMigrations != 0 || res.Source.SchemaVersion != 3 {
		t.Errorf("restore result = %+v", res)
	}
	wantPath, _ := filepath.Abs(env.dbPath)
	if res.Database.Path != wantPath {
		t.Errorf("restored path = %q, want %q", res.Database.Path, wantPath)
	}
	assertNoStagedFiles(t, env.dataDir)
	mustNotExist(t, env.dbPath+"-wal")
	mustNotExist(t, env.dbPath+"-shm")

	// The restored database is usable, verified and back at the backup point.
	env.open(migrations.FS)
	if got := len(env.listEvents()); got != before {
		t.Errorf("restored events = %d, want %d", got, before)
	}
	tasks := env.listTasks()
	if len(tasks) != 1 || tasks[0].Title != "Original task" || tasks[0].Status != task.StatusActive || tasks[0].CompletedAt != nil {
		t.Errorf("restored task = %+v", tasks)
	}
	ok, messages, err := sqlite.IntegrityCheck(ctx, env.db)
	if err != nil || !ok {
		t.Errorf("restored integrity_check = %v, %v, err = %v", ok, messages, err)
	}
	probe, err := sqlite.Inspect(ctx, env.db, env.dbPath)
	if err != nil || probe.ForeignKeyViolations != 0 {
		t.Errorf("restored probe = %+v, err = %v", probe, err)
	}
	status, err := sqlite.Status(ctx, env.db, migrations.FS)
	if err != nil || status.CurrentVersion != 3 || len(status.Pending) != 0 {
		t.Errorf("restored status = %+v, err = %v", status, err)
	}
}

func TestRestoreToNewLocationAndUpgradeOldSchema(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()
	created, err := env.service.Create(ctx)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Restore to a location with no database: no overwrite permission needed.
	freshDir := filepath.Join(t.TempDir(), "fresh")
	freshTarget := filepath.Join(freshDir, "nested", "alaya.db")
	freshService := backup.NewService(
		sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS),
		filepath.Join(freshDir, "backups"),
		freshTarget,
	)
	res, err := freshService.Restore(ctx, created.Path, false)
	if err != nil {
		t.Fatalf("restore to new location: %v", err)
	}
	if res.Replaced {
		t.Error("Replaced = true for a target that did not exist")
	}
	if res.Database.SchemaVersion != 3 || res.Database.PendingMigrations != 0 {
		t.Errorf("restored info = %+v", res.Database)
	}
	if _, err := os.Stat(freshTarget); err != nil {
		t.Fatalf("restored database missing: %v", err)
	}
	restoredDB := openSQLite(t, freshTarget, false)
	q := lifecycle.NewQueryService(sqlite.NewLifecycleStore(restoredDB))
	events, err := q.ListEvents(ctx, lifecycle.EventFilter{Limit: 100})
	if err != nil || len(events) != 3 {
		t.Errorf("restored events = %d, err = %v", len(events), err)
	}
	if err := restoredDB.Close(); err != nil {
		t.Fatalf("close restored db: %v", err)
	}

	// Build a schema v1 backup (only migration 0001 + instance metadata), then
	// restore it with this build: migration 0002 is applied to the staged copy.
	body0001, err := fs.ReadFile(migrations.FS, "0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001_init.sql: %v", err)
	}
	only0001 := fstest.MapFS{"0001_init.sql": &fstest.MapFile{Data: body0001}}
	legacyPath := filepath.Join(t.TempDir(), "legacy.db")
	legacyDB := openSQLite(t, legacyPath, true)
	if _, err := sqlite.Apply(ctx, legacyDB, only0001, nil); err != nil {
		t.Fatalf("apply 0001: %v", err)
	}
	instanceID, _, _, err := sqlite.EnsureInstance(ctx, legacyDB, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("EnsureInstance: %v", err)
	}
	legacyBackup := filepath.Join(t.TempDir(), "legacy-backup.db")
	if err := sqlite.NewBackupEngine(legacyDB, testBusyTimeout, only0001).BackupTo(ctx, legacyBackup); err != nil {
		t.Fatalf("backup legacy db: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	verifier := sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS)
	legacyInfo, err := verifier.VerifyFile(ctx, legacyBackup)
	if err != nil {
		t.Fatalf("VerifyFile legacy backup: %v", err)
	}
	if legacyInfo.SchemaVersion != 1 || legacyInfo.LatestVersion != 3 || legacyInfo.PendingMigrations != 2 {
		t.Fatalf("legacy backup info = %+v", legacyInfo)
	}

	upgradedPath := filepath.Join(t.TempDir(), "upgraded", "alaya.db")
	upgradeService := backup.NewService(
		sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS),
		filepath.Join(t.TempDir(), "backups"),
		upgradedPath,
	)
	upgraded, err := upgradeService.Restore(ctx, legacyBackup, false)
	if err != nil {
		t.Fatalf("restore legacy backup: %v", err)
	}
	if upgraded.Source.SchemaVersion != 1 || upgraded.Database.SchemaVersion != 3 || upgraded.Database.PendingMigrations != 0 {
		t.Errorf("upgrade restore result = %+v", upgraded)
	}
	upgradedDB := openSQLite(t, upgradedPath, false)
	storedID, _, ok, err := sqlite.ReadInstance(ctx, upgradedDB)
	if err != nil || !ok || storedID != instanceID {
		t.Errorf("instance metadata after upgrade restore: id=%q want %q ok=%v err=%v", storedID, instanceID, ok, err)
	}
	status, err := sqlite.Status(ctx, upgradedDB, migrations.FS)
	if err != nil || status.CurrentVersion != 3 || status.LatestVersion != 3 || len(status.Pending) != 0 {
		t.Errorf("status after upgrade restore = %+v, err = %v", status, err)
	}
	if _, err := lifecycle.NewQueryService(sqlite.NewLifecycleStore(upgradedDB)).ListEvents(ctx, lifecycle.EventFilter{}); err != nil {
		t.Errorf("lifecycle query on upgraded db: %v", err)
	}
	if err := upgradedDB.Close(); err != nil {
		t.Fatalf("close upgraded db: %v", err)
	}
}

func TestRestoreRejectsInvalidSourcesWithoutTouchingTarget(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()
	env.close()

	original, err := os.ReadFile(env.dbPath)
	if err != nil {
		t.Fatalf("read target db: %v", err)
	}
	svc := backup.NewService(sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS), env.backupDir, env.dbPath)

	assertUntouched := func(label string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: expected restore error", label)
		}
		after, readErr := os.ReadFile(env.dbPath)
		if readErr != nil {
			t.Fatalf("%s: read target db: %v", label, readErr)
		}
		if !bytes.Equal(original, after) {
			t.Errorf("%s: failed restore modified the target database", label)
		}
	}

	// Missing file.
	_, err = svc.Restore(ctx, filepath.Join(t.TempDir(), "missing.db"), true)
	assertUntouched("missing source", err)

	// Not a SQLite database at all.
	garbage := filepath.Join(t.TempDir(), "garbage.db")
	if err := os.WriteFile(garbage, []byte("this is not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	_, err = svc.Restore(ctx, garbage, true)
	assertUntouched("garbage source", err)

	// A valid SQLite database that is not an ALAYA database.
	foreignDir := t.TempDir()
	foreignPath := filepath.Join(foreignDir, "foreign.db")
	foreignDB := openSQLite(t, foreignPath, true)
	if _, err := foreignDB.Exec("CREATE TABLE unrelated (id TEXT PRIMARY KEY); INSERT INTO unrelated (id) VALUES ('x');"); err != nil {
		t.Fatalf("create foreign db: %v", err)
	}
	if err := foreignDB.Close(); err != nil {
		t.Fatalf("close foreign db: %v", err)
	}
	// Convert it to a single-file backup-style copy via VACUUM INTO.
	foreignCopy := filepath.Join(t.TempDir(), "foreign-copy.db")
	foreignDB = openSQLite(t, foreignPath, false)
	if _, err := foreignDB.ExecContext(ctx, "VACUUM INTO ?", foreignCopy); err != nil {
		t.Fatalf("vacuum foreign db: %v", err)
	}
	_ = foreignDB.Close()
	_, err = svc.Restore(ctx, foreignCopy, true)
	if err == nil || !strings.Contains(err.Error(), "not an ALAYA database") {
		t.Errorf("foreign source error = %v, want not an ALAYA database", err)
	}
	assertUntouched("foreign source", err)

	// Source newer than this build supports.
	extFS := overlayFS(t, map[string]string{
		"0004_future.sql": "CREATE TABLE future_table (id TEXT PRIMARY KEY);",
	})
	extEnv := newDataEnv(t, extFS)
	extEnv.seed()
	extBackup, err := extEnv.service.Create(ctx)
	if err != nil {
		t.Fatalf("create future backup: %v", err)
	}
	extEnv.close()
	_, err = svc.Restore(ctx, extBackup.Path, true)
	if err == nil || !strings.Contains(err.Error(), "newer than this build supports") {
		t.Errorf("newer source error = %v, want newer than this build supports", err)
	}
	assertUntouched("newer source", err)

	// The target is still a healthy database after all refused restores.
	env.open(migrations.FS)
	if got := len(env.listEvents()); got != 3 {
		t.Errorf("target events = %d, want 3", got)
	}
}

type fakeStore struct {
	backupErr  error
	verifyErr  error
	verifyInfo backup.FileInfo
	restoreRes backup.RestoreResult
	restoreErr error

	backupDest    string
	restoreSource string
	restoreTarget string
	restoreFlag   bool
}

func (f *fakeStore) BackupTo(_ context.Context, dest string) error {
	f.backupDest = dest
	if f.backupErr != nil {
		return f.backupErr
	}
	return os.WriteFile(dest, []byte("snapshot"), 0o600)
}

func (f *fakeStore) VerifyFile(_ context.Context, path string) (backup.FileInfo, error) {
	if f.verifyErr != nil {
		return backup.FileInfo{}, f.verifyErr
	}
	info := f.verifyInfo
	info.Path = path
	return info, nil
}

func (f *fakeStore) RestoreFile(_ context.Context, sourcePath, targetPath string, replace bool) (backup.RestoreResult, error) {
	f.restoreSource = sourcePath
	f.restoreTarget = targetPath
	f.restoreFlag = replace
	return f.restoreRes, f.restoreErr
}

func TestServiceEdgeCasesWithFakeStore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	dbPath := filepath.Join(dir, "alaya.db")

	if _, err := backup.NewService(nil, backupDir, dbPath).Create(ctx); err == nil {
		t.Error("Create succeeded with nil store")
	}
	if _, err := backup.NewService(nil, backupDir, dbPath).Restore(ctx, "x.db", false); err == nil {
		t.Error("Restore succeeded with nil store")
	}

	// Verification failure removes the unverified snapshot.
	store := &fakeStore{verifyErr: errors.New("bad snapshot")}
	svc := backup.NewService(store, backupDir, dbPath)
	if _, err := svc.Create(ctx); err == nil || !strings.Contains(err.Error(), "verify backup") {
		t.Fatalf("Create verify error = %v", err)
	}
	if store.backupDest == "" {
		t.Fatal("BackupTo was not called")
	}
	mustNotExist(t, store.backupDest)

	// Snapshot with pending migrations is rejected and removed.
	store = &fakeStore{verifyInfo: backup.FileInfo{SchemaVersion: 1, LatestVersion: 3, PendingMigrations: 1}}
	svc = backup.NewService(store, backupDir, dbPath)
	if _, err := svc.Create(ctx); err == nil || !strings.Contains(err.Error(), "pending migration") {
		t.Fatalf("Create pending error = %v", err)
	}
	mustNotExist(t, store.backupDest)

	// BackupTo failure is reported and creates nothing.
	store = &fakeStore{backupErr: errors.New("disk full")}
	svc = backup.NewService(store, backupDir, dbPath)
	if _, err := svc.Create(ctx); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("Create backup error = %v", err)
	}

	// Successful create passes the expected directory and returns the info.
	store = &fakeStore{verifyInfo: backup.FileInfo{SchemaVersion: 3, LatestVersion: 3, SizeBytes: 42}}
	svc = backup.NewService(store, backupDir, dbPath)
	created, err := svc.Create(ctx)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if filepath.Dir(created.Path) != backupDir || created.Info.SizeBytes != 42 {
		t.Errorf("Create result = %+v", created)
	}

	// Restore validates arguments and passes target/replace through.
	store = &fakeStore{}
	svc = backup.NewService(store, backupDir, dbPath)
	if _, err := svc.Restore(ctx, "  ", true); err == nil || !strings.Contains(err.Error(), "backup file path is required") {
		t.Errorf("Restore blank source error = %v", err)
	}
	if _, err := backup.NewService(store, backupDir, "").Restore(ctx, "b.db", true); err == nil || !strings.Contains(err.Error(), "database path is empty") {
		t.Errorf("Restore empty target error = %v", err)
	}
	store = &fakeStore{restoreRes: backup.RestoreResult{Replaced: true}}
	svc = backup.NewService(store, backupDir, dbPath)
	if _, err := svc.Restore(ctx, "backup.db", true); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if store.restoreSource != "backup.db" || store.restoreTarget != dbPath || !store.restoreFlag {
		t.Errorf("RestoreFile args = source %q target %q replace %v", store.restoreSource, store.restoreTarget, store.restoreFlag)
	}
}

func TestRestoreNoReplaceExistingTarget(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()
	created, err := env.service.Create(ctx)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	env.close()

	before, err := os.ReadFile(env.dbPath)
	if err != nil {
		t.Fatalf("read target db: %v", err)
	}
	svc := backup.NewService(sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS), env.backupDir, env.dbPath)
	_, err = svc.Restore(ctx, created.Path, false)
	if !errors.Is(err, backup.ErrTargetExists) {
		t.Fatalf("Restore(replace=false) error = %v, want ErrTargetExists", err)
	}
	after, err := os.ReadFile(env.dbPath)
	if err != nil {
		t.Fatalf("read target db after refused restore: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("refused restore modified the existing database file")
	}
	assertNoStagedFiles(t, env.dataDir)

	// The target is still a healthy database with its original contents.
	env.open(migrations.FS)
	if got := len(env.listEvents()); got != 3 {
		t.Errorf("events after refused restore = %d, want 3", got)
	}
}

func TestRestoreConcurrentNoReplace(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()
	created, err := env.service.Create(ctx)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	env.close()

	const rounds = 3
	const workers = 8
	for round := 0; round < rounds; round++ {
		targetDir := filepath.Join(t.TempDir(), "concurrent")
		target := filepath.Join(targetDir, "alaya.db")
		svc := backup.NewService(
			sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS),
			filepath.Join(t.TempDir(), "backups"),
			target,
		)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, workers)
		results := make([]backup.RestoreResult, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				results[idx], errs[idx] = svc.Restore(ctx, created.Path, false)
			}(i)
		}
		close(start)
		wg.Wait()

		successes := 0
		for i := 0; i < workers; i++ {
			switch {
			case errs[i] == nil:
				successes++
				if results[i].Replaced {
					t.Errorf("round %d worker %d reported Replaced=true for a fresh target", round, i)
				}
			case errors.Is(errs[i], backup.ErrTargetExists):
			default:
				t.Fatalf("round %d worker %d unexpected error: %v", round, i, errs[i])
			}
		}
		if successes != 1 {
			t.Fatalf("round %d successes = %d, want exactly 1 (concurrent no-replace restores must never overwrite)", round, successes)
		}
		assertNoStagedFiles(t, targetDir)

		info, err := sqlite.NewBackupEngine(nil, testBusyTimeout, migrations.FS).VerifyFile(ctx, target)
		if err != nil {
			t.Fatalf("round %d verify installed target: %v", round, err)
		}
		if info.SchemaVersion != 3 || info.LatestVersion != 3 || info.PendingMigrations != 0 {
			t.Errorf("round %d installed info = %+v", round, info)
		}
		db := openSQLite(t, target, false)
		events, err := lifecycle.NewQueryService(sqlite.NewLifecycleStore(db)).ListEvents(ctx, lifecycle.EventFilter{Limit: 100})
		if err != nil || len(events) != 3 {
			t.Errorf("round %d restored events = %d, err = %v, want 3", round, len(events), err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("round %d close target: %v", round, err)
		}
	}
}

func TestRestoreFailurePreservesExistingDatabase(t *testing.T) {
	ctx := context.Background()
	env := newDataEnv(t, migrations.FS)
	env.seed()
	env.close()

	before, err := os.ReadFile(env.dbPath)
	if err != nil {
		t.Fatalf("read existing db: %v", err)
	}
	// A sidecar file next to the existing database must survive every failure
	// that happens before installation.
	sidecar := env.dbPath + "-journal"
	if err := os.WriteFile(sidecar, []byte("stale-journal-marker"), 0o600); err != nil {
		t.Fatalf("write sidecar marker: %v", err)
	}

	// Build a schema-v1 backup (only migration 0001 + instance metadata).
	body0001, err := fs.ReadFile(migrations.FS, "0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001_init.sql: %v", err)
	}
	only0001 := fstest.MapFS{"0001_init.sql": &fstest.MapFile{Data: body0001}}
	legacyPath := filepath.Join(t.TempDir(), "legacy.db")
	legacyDB := openSQLite(t, legacyPath, true)
	if _, err := sqlite.Apply(ctx, legacyDB, only0001, nil); err != nil {
		t.Fatalf("apply 0001: %v", err)
	}
	if _, _, _, err := sqlite.EnsureInstance(ctx, legacyDB, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("EnsureInstance: %v", err)
	}
	legacyBackup := filepath.Join(t.TempDir(), "legacy-backup.db")
	if err := sqlite.NewBackupEngine(legacyDB, testBusyTimeout, only0001).BackupTo(ctx, legacyBackup); err != nil {
		t.Fatalf("backup legacy db: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	// A broken migration makes the staged migration step fail after the
	// backup was verified and copied, with replace=true on an existing target.
	brokenFS := overlayFS(t, map[string]string{"0002_lifecycle_core.sql": "CREATE TABLE broken ("})
	svc := backup.NewService(sqlite.NewBackupEngine(nil, testBusyTimeout, brokenFS), env.backupDir, env.dbPath)
	if _, err := svc.Restore(ctx, legacyBackup, true); err == nil {
		t.Fatal("restore with broken staged migration succeeded")
	} else if !strings.Contains(err.Error(), "migrate staged database") {
		t.Fatalf("unexpected restore error: %v", err)
	}

	after, err := os.ReadFile(env.dbPath)
	if err != nil {
		t.Fatalf("read existing db after failed restore: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("failed restore modified the existing database bytes")
	}
	if got, err := os.ReadFile(sidecar); err != nil || string(got) != "stale-journal-marker" {
		t.Errorf("failed restore touched existing sidecar: content=%q err=%v", got, err)
	}
	assertNoStagedFiles(t, env.dataDir)

	// Remove the marker so SQLite opens the existing database normally, then
	// confirm it is still healthy and complete.
	if err := os.Remove(sidecar); err != nil {
		t.Fatalf("remove sidecar marker: %v", err)
	}
	env.open(migrations.FS)
	if got := len(env.listEvents()); got != 3 {
		t.Errorf("existing database events after failed restore = %d, want 3", got)
	}
	status, err := sqlite.Status(ctx, env.db, migrations.FS)
	if err != nil || status.CurrentVersion != 3 || status.LatestVersion != 3 || len(status.Pending) != 0 {
		t.Errorf("existing database status after failed restore = %+v, err = %v", status, err)
	}
}
