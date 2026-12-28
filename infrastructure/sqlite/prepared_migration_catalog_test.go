package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPreparedManifestClassifies078AsOfflineBaseConservingWithNamedVerifier(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[78]
	if !ok {
		t.Fatal("missing 078 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierRepairEpochZeroHookUsage {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierRepairEpochZeroHookUsage)
	}
	if entry.OwnerIssue != "2316" {
		t.Fatalf("owner = %q, want 2316", entry.OwnerIssue)
	}
}

func TestPreparedManifestClassifies079AsOfflineBaseConservingWithNamedVerifier(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[79]
	if !ok {
		t.Fatal("missing 079 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropRetiredTable {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropRetiredTable)
	}
	if entry.OwnerIssue != "2317" {
		t.Fatalf("owner = %q, want 2317", entry.OwnerIssue)
	}
}

func TestPreparedManifestClassifies080AsOfflineBaseConservingWithNamedVerifier(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[80]
	if !ok {
		t.Fatal("missing 080 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropSearchProjectionFamily {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropSearchProjectionFamily)
	}
	if entry.OwnerIssue != "2319" {
		t.Fatalf("owner = %q, want 2319", entry.OwnerIssue)
	}
}

func TestPreparedManifestClassifies081AsOfflineRestoreDedupeArchive(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[81]
	if !ok {
		t.Fatal("missing 081 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawRestoreDedupeArchive {
		t.Fatalf("law = %q, want restore_dedupe_archive", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropDedupeArchive {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropDedupeArchive)
	}
	if entry.OwnerIssue != "2324" {
		t.Fatalf("owner = %q, want 2324", entry.OwnerIssue)
	}
}

func TestPreparedManifestClassifies082AsOfflineDecodePayloadsDropCodec(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[82]
	if !ok {
		t.Fatal("missing 082 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawDecodePayloadsDropCodec {
		t.Fatalf("law = %q, want decode_payloads_drop_codec", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropEncodedPayloads {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropEncodedPayloads)
	}
	if entry.OwnerIssue != "2323" {
		t.Fatalf("owner = %q, want 2323", entry.OwnerIssue)
	}
}

func TestPreparedManifestClassifies084AsOfflineDropArchiveSegments(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[84]
	if !ok {
		t.Fatal("missing 084 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropArchiveSegments {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropArchiveSegments)
	}
	if entry.OwnerIssue != "2326" {
		t.Fatalf("owner = %q, want 2326", entry.OwnerIssue)
	}
	if entry.Name != "000084_drop_archive_segments.sql" {
		t.Fatalf("name = %q", entry.Name)
	}
}

func TestPreparedManifestClassifies085AsOfflineDropMemoryEdges(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[85]
	if !ok {
		t.Fatal("missing 085 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropMemoryEdges {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropMemoryEdges)
	}
	if entry.OwnerIssue != "2327" {
		t.Fatalf("owner = %q, want 2327", entry.OwnerIssue)
	}
	if entry.Name != "000085_drop_memory_edges.sql" {
		t.Fatalf("name = %q", entry.Name)
	}
}

func TestPreparedManifestClassifies086AsOfflineDropCompatSurface(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[86]
	if !ok {
		t.Fatal("missing 086 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropCompatSurface {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropCompatSurface)
	}
	if entry.OwnerIssue != "2322" {
		t.Fatalf("owner = %q, want 2322", entry.OwnerIssue)
	}
	if entry.Name != "000086_drop_legacy_source_hook.sql" {
		t.Fatalf("name = %q", entry.Name)
	}
}

func TestPreparedManifestClassifies083AsOfflineDropBodyRetention(t *testing.T) {
	t.Parallel()
	entry, ok := preparedMigrationManifest[83]
	if !ok {
		t.Fatal("missing 083 manifest entry")
	}
	if entry.Class != MigrationDataDependentOffline {
		t.Fatalf("class = %q, want data_dependent_offline", entry.Class)
	}
	if entry.ConservationLawID != ConservationLawBaseConserving {
		t.Fatalf("law = %q, want base_conserving", entry.ConservationLawID)
	}
	if entry.SemanticVerifierID != SemanticVerifierDropBodyRetention {
		t.Fatalf("verifier = %q, want %q", entry.SemanticVerifierID, SemanticVerifierDropBodyRetention)
	}
	if entry.OwnerIssue != "2325" {
		t.Fatalf("owner = %q, want 2325", entry.OwnerIssue)
	}
}

func TestBuildPreparedMigrationPlanClassifiesExactSuffix(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/store.db"
	if err := NewStoreManagementDatasource(NewDatabase(path, preparedMigrationsBefore(t, 35))).Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", sqliteImmutableDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	plan, err := BuildPreparedMigrationPlan(ctx, db, preparedMigrations(t))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Current != 34 || plan.Latest != 89 || len(plan.Pending) != 54 || !plan.Offline || len(plan.Digest) != 64 {
		t.Fatalf("plan = %+v", plan)
	}
	want := map[int64]MigrationExecutionClass{
		35: MigrationDataDependentOffline,
		36: MigrationConstantInPlace,
		37: MigrationConstantInPlace,
		38: MigrationConstantInPlace,
		39: MigrationConstantInPlace,
		40: MigrationConstantInPlace,
		41: MigrationConstantInPlace,
		42: MigrationConstantInPlace,
		43: MigrationConstantInPlace,
		44: MigrationConstantInPlace,
		45: MigrationDataDependentOffline,
		46: MigrationConstantInPlace,
		47: MigrationConstantInPlace,
		49: MigrationConstantInPlace,
		50: MigrationConstantInPlace,
		51: MigrationConstantInPlace,
		52: MigrationConstantInPlace,
		53: MigrationConstantInPlace,
		54: MigrationConstantInPlace,
		55: MigrationConstantInPlace,
		56: MigrationConstantInPlace,
		57: MigrationConstantInPlace,
		58: MigrationConstantInPlace,
		59: MigrationConstantInPlace,
		60: MigrationConstantInPlace,
		61: MigrationConstantInPlace,
		62: MigrationConstantInPlace,
		63: MigrationConstantInPlace,
		64: MigrationConstantInPlace,
		65: MigrationConstantInPlace,
		66: MigrationConstantInPlace,
		67: MigrationConstantInPlace,
		68: MigrationConstantInPlace,
		69: MigrationConstantInPlace,
		70: MigrationConstantInPlace,
		71: MigrationConstantInPlace,
		72: MigrationConstantInPlace,
		73: MigrationConstantInPlace,
		74: MigrationConstantInPlace,
		75: MigrationConstantInPlace,
		76: MigrationDataDependentOffline,
		77: MigrationConstantInPlace,
		78: MigrationDataDependentOffline,
		79: MigrationDataDependentOffline,
		80: MigrationDataDependentOffline,
		81: MigrationDataDependentOffline,
		82: MigrationDataDependentOffline,
		83: MigrationDataDependentOffline,
		84: MigrationDataDependentOffline,
		85: MigrationDataDependentOffline,
		86: MigrationDataDependentOffline,
		87: MigrationDataDependentOffline,
		88: MigrationConstantInPlace,
		89: MigrationConstantInPlace,
	}
	for _, migration := range plan.Pending {
		if migration.Class != want[migration.Version] {
			t.Fatalf("migration %d class = %q", migration.Version, migration.Class)
		}
	}
}

func TestBuildPreparedMigrationPlanRejectsChangedManifestBody(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/store.db"
	if err := NewStoreManagementDatasource(NewDatabase(path, preparedMigrationsBefore(t, 35))).Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	changed := cloneMigrationFS(t, preparedMigrations(t))
	changed["000035_add_session_lookup_projection_index.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")}
	db, err := sql.Open("sqlite", sqliteImmutableDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err = BuildPreparedMigrationPlan(ctx, db, changed); err == nil {
		t.Fatal("plan accepted a migration body that does not match the reviewed manifest")
	}
}

func TestBuildPreparedMigrationPlanRejectsMissingAppliedPrefixMigration(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/store.db"
	if err := NewStoreManagementDatasource(NewDatabase(path, preparedMigrationsBefore(t, 35))).Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	migrations := cloneMigrationFS(t, preparedMigrations(t))
	delete(migrations, "000020_add_session_model.sql")
	db, err := sql.Open("sqlite", sqliteImmutableDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err = BuildPreparedMigrationPlan(ctx, db, migrations); err == nil || !strings.Contains(err.Error(), "exact catalog prefix") {
		t.Fatalf("BuildPreparedMigrationPlan() error = %v, want exact-prefix rejection", err)
	}
}

func TestBuildPreparedMigrationPlanRejectsCatalogAndLedgerMissingVersion20(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/store.db"
	defectiveBefore := cloneMigrationFS(t, preparedMigrationsBefore(t, 35))
	delete(defectiveBefore, "000020_add_session_model.sql")
	if err := NewStoreManagementDatasource(NewDatabase(path, defectiveBefore)).Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	migrations := cloneMigrationFS(t, preparedMigrations(t))
	delete(migrations, "000020_add_session_model.sql")
	db, err := sql.Open("sqlite", sqliteImmutableDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err = BuildPreparedMigrationPlan(ctx, db, migrations); err == nil || !strings.Contains(err.Error(), "discontinuity at version 20") {
		t.Fatalf("BuildPreparedMigrationPlan() error = %v, want catalog discontinuity at version 20", err)
	}
}

func TestBuildPreparedMigrationPlanRejectsMissingManifestMigration(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/store.db"
	if err := NewStoreManagementDatasource(NewDatabase(path, preparedMigrationsBefore(t, 35))).Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	migrations := cloneMigrationFS(t, preparedMigrations(t))
	delete(migrations, "000050_fix_search_projection_insert_inventory_drift.sql")
	db, err := sql.Open("sqlite", sqliteImmutableDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err = BuildPreparedMigrationPlan(ctx, db, migrations); err == nil || !strings.Contains(err.Error(), "migration 50") {
		t.Fatalf("BuildPreparedMigrationPlan() error = %v, want manifest rejection naming version 50", err)
	}
}

func TestExecuteExactMigrationRejectsCatalogIdentityDrift(t *testing.T) {
	t.Parallel()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err = ensureSchemaMigrationsTable(context.Background(), db); err != nil {
		t.Fatal(err)
	}

	body := []byte(`CREATE TABLE exact_catalog_test (id INTEGER PRIMARY KEY);`)
	sum := sha256.Sum256(body)
	valid := embeddedMigration{
		version: 1,
		name:    "000001_exact.sql",
		body:    body,
		digest:  hex.EncodeToString(sum[:]),
	}
	tests := map[string]embeddedMigration{
		"version": {version: 2, name: valid.name, body: valid.body, digest: valid.digest},
		"name":    {version: 1, name: "nested/000001_exact.sql", body: valid.body, digest: valid.digest},
		"digest":  {version: 1, name: valid.name, body: valid.body, digest: strings.Repeat("0", 64)},
	}
	for name, migration := range tests {
		t.Run(name, func(t *testing.T) {
			if err := executeExactMigration(context.Background(), db, migration); err == nil {
				t.Fatal("executeExactMigration() error = nil")
			}
		})
	}

	var created int
	if err = db.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='exact_catalog_test'`).Scan(&created); err != nil {
		t.Fatal(err)
	}
	if created != 0 {
		t.Fatalf("table created after rejected exact catalog entry: %d", created)
	}
}

func TestDatabaseMigrateUsesExactCatalogExecutor(t *testing.T) {
	t.Parallel()

	migrations := fstest.MapFS{
		"000001_exact.sql": {Data: []byte(`CREATE TABLE exact_catalog_test (id INTEGER PRIMARY KEY);`)},
	}
	database := NewDatabase(filepath.Join(t.TempDir(), "traceary.db"), migrations)
	if err := NewStoreManagementDatasource(database).Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	db, err := sql.Open("sqlite", sqliteReadOnlyDSN(database.Path()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var name string
	if err = db.QueryRow(`SELECT name FROM schema_migrations WHERE version=1`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "000001_exact.sql" {
		t.Fatalf("migration name = %q", name)
	}
}

func preparedMigrations(t *testing.T) fs.FS {
	t.Helper()
	dir, err := filepath.Abs("../../schema/sqlite/migrations")
	if err != nil {
		t.Fatal(err)
	}
	return os.DirFS(dir)
}

func preparedMigrationsBefore(t *testing.T, before int64) fs.FS {
	t.Helper()
	source := preparedMigrations(t)
	paths, err := fs.Glob(source, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	result := fstest.MapFS{}
	for _, path := range paths {
		version, parseErr := parseMigrationVersion(path)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		if version >= before {
			continue
		}
		body, readErr := fs.ReadFile(source, path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		result[path] = &fstest.MapFile{Data: body}
	}
	return result
}

func cloneMigrationFS(t *testing.T, source fs.FS) fstest.MapFS {
	t.Helper()
	result := fstest.MapFS{}
	paths, err := fs.Glob(source, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		body, readErr := fs.ReadFile(source, path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		result[path] = &fstest.MapFile{Data: body}
	}
	return result
}
