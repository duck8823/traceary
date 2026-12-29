package sqlite

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRuntimeSQLiteOpenInventoryIsExplicit(t *testing.T) {
	_, current, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(current), "..", ".."))
	allowed := map[string]int{
		"infrastructure/sqlite/compaction_sqlite.go":                        2, // EX-held candidate in-memory probe plus immutable source inspect; cover checkpoint is gone.
		"infrastructure/sqlite/compaction_copy_filter.go":                   2, // EX-held work copy plus EX-held in-place incremental vacuum.
		"infrastructure/sqlite/database.go":                                 2, // in-memory driver probe plus O(1) mode=ro inspect; no coordinated lease.
		"infrastructure/sqlite/ended_session_inspector.go":                  1, // mode=ro bounded ended-session probe; no coordinated lease, no dbstat.
		"infrastructure/sqlite/oneoff_repair_inspect.go":                    1, // mode=ro O(1) doctor probe; PK + EXISTS only, no coordinated lease.
		"infrastructure/sqlite/outstanding_refinement_request_inspector.go": 1, // mode=ro or immutable single-row ledger read; no coordinated lease, creates no file.
		"infrastructure/sqlite/page_metadata_inspector.go":                  1, // mode=ro O(1) doctor probe; no coordinated lease, no dbstat.
		"infrastructure/sqlite/prepared_migration_recipe.go":                1, // owned offline candidate only.
		"infrastructure/sqlite/prepared_upgrade_migration_recipe.go":        1, // reopen installed VACUUM INTO candidate after copy-back; owned candidate only.
		"infrastructure/sqlite/drop_encoded_payloads.go":                    1, // rolled-back write probe on the owned candidate only.
		"cmd/store-benchmark/body_locality.go":                              3, // scratch locality fixtures only; never the live store.
	}
	seen := map[string]int{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("read runtime SQLite opener: %w", readErr)
		}
		count := bytes.Count(body, []byte(`sql.Open("sqlite"`))
		if count == 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		seen[filepath.ToSlash(rel)] = count
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, count := range seen {
		if allowed[path] != count {
			t.Errorf("unclassified direct SQLite opens: %s count=%d", path, count)
		}
	}
	for path, count := range allowed {
		if seen[path] != count {
			t.Errorf("direct SQLite inventory changed: %s got=%d want=%d", path, seen[path], count)
		}
	}
}
