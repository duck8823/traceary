package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

type outstandingRequestFixture struct {
	path string
	db   *Database
	ds   *ConsolidationRequestDatasource
}

func newOutstandingRequestFixture(t *testing.T) outstandingRequestFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "traceary.db")
	db := NewDatabase(path, preparedMigrations(t))
	if err := NewStoreManagementDatasource(db).Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	return outstandingRequestFixture{path: path, db: db, ds: NewConsolidationRequestDatasource(db)}
}

func (f outstandingRequestFixture) save(t *testing.T, session, event string) {
	t.Helper()
	request, err := model.NewConsolidationRequest(types.SessionID(session), "codex", time.Date(2026, 12, 29, 1, 2, 3, 0, time.UTC),
		types.EventID(event), "work", 105, 100, false, types.ConsolidationDeliveryNone)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := f.ds.Save(context.Background(), request); err != nil || !saved {
		t.Fatalf("Save() = %v, %v", saved, err)
	}
}

func (f outstandingRequestFixture) stamp(t *testing.T, session string, outcome types.ConsolidationRefineOutcome) {
	t.Helper()
	if marked, err := f.ds.MarkRefineOutcome(context.Background(), model.ConsolidationRefineStamp{
		SessionID: types.SessionID(session), Outcome: outcome, ProducedBy: "agent", At: time.Now(),
	}); err != nil || !marked {
		t.Fatalf("MarkRefineOutcome() = %v, %v", marked, err)
	}
}

func outstandingEvent(t *testing.T, inspector *OutstandingRefinementRequestInspector, path, session string) string {
	t.Helper()
	found, err := inspector.FindOutstanding(context.Background(), path, types.SessionID(session))
	if err != nil {
		t.Fatalf("FindOutstanding() error = %v", err)
	}
	request, ok := found.Value()
	if !ok {
		return ""
	}
	return request.AtEventID().String()
}

func TestOutstandingRefinementRequestInspector_FindOutstanding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(t *testing.T, f outstandingRequestFixture)
		want    string
	}{
		{name: "no request", arrange: func(*testing.T, outstandingRequestFixture) {}},
		{name: "request of another session", arrange: func(t *testing.T, f outstandingRequestFixture) { f.save(t, "other", "evt-1") }},
		{name: "open request", arrange: func(t *testing.T, f outstandingRequestFixture) { f.save(t, "sess-1", "evt-1") }, want: "evt-1"},
		{name: "newest of two open requests", arrange: func(t *testing.T, f outstandingRequestFixture) {
			f.save(t, "sess-1", "evt-1")
			f.save(t, "sess-1", "evt-2")
		}, want: "evt-2"},
		{name: "accepted request hides an older open one", arrange: func(t *testing.T, f outstandingRequestFixture) {
			f.save(t, "sess-1", "evt-1")
			f.save(t, "sess-1", "evt-2")
			f.stamp(t, "sess-1", types.ConsolidationRefineAccepted)
		}},
		{name: "rejected request", arrange: func(t *testing.T, f outstandingRequestFixture) {
			f.save(t, "sess-1", "evt-1")
			f.stamp(t, "sess-1", types.ConsolidationRefineRejected)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newOutstandingRequestFixture(t)
			tt.arrange(t, f)
			if got := outstandingEvent(t, NewOutstandingRefinementRequestInspector(), f.path, "sess-1"); got != tt.want {
				t.Errorf("covers-to = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOutstandingRefinementRequestInspector_ReadsFromUnwritableDirectory(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"store is closed", "store is open in another process"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newOutstandingRequestFixture(t)
			f.save(t, "sess-1", "evt-1")
			if name != "store is closed" {
				db, err := f.db.open(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Close() })
				// A write that only exists in the WAL must be visible.
				f.save(t, "sess-1", "evt-2")
			}
			dir := filepath.Dir(f.path)
			before := storeDirectoryState(t, dir)
			if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- directory made read-only on purpose
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302 -- restore for cleanup

			want := "evt-1"
			if name != "store is closed" {
				want = "evt-2"
			}
			if got := outstandingEvent(t, NewOutstandingRefinementRequestInspector(), f.path, "sess-1"); got != want {
				t.Errorf("covers-to = %q, want %q", got, want)
			}
			if diff := cmp.Diff(before, storeDirectoryState(t, dir)); diff != "" {
				t.Errorf("store directory changed (-before +after):\n%s", diff)
			}
		})
	}
}

func TestOutstandingRefinementRequestInspector_ReadsWALThroughSymlink(t *testing.T) {
	t.Parallel()

	f := newOutstandingRequestFixture(t)
	f.save(t, "sess-1", "evt-1")
	db, err := f.db.open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f.save(t, "sess-1", "evt-2")
	link := filepath.Join(t.TempDir(), "linked.db")
	if err := os.Symlink(f.path, link); err != nil {
		t.Fatal(err)
	}
	if got := outstandingEvent(t, NewOutstandingRefinementRequestInspector(), link, "sess-1"); got != "evt-2" {
		t.Errorf("covers-to = %q, want the row that is only in the WAL", got)
	}
}

func TestOutstandingRefinementRequestInspector_RereadsWhenWriterAppears(t *testing.T) {
	t.Parallel()

	f := newOutstandingRequestFixture(t)
	f.save(t, "sess-1", "evt-1")
	wrote := false
	inspector := &OutstandingRefinementRequestInspector{afterRead: func() {
		if !wrote {
			wrote = true
			f.save(t, "sess-1", "evt-2")
		}
	}}
	if got := outstandingEvent(t, inspector, f.path, "sess-1"); got != "evt-2" {
		t.Errorf("covers-to = %q, want evt-2", got)
	}
}

func TestOutstandingRefinementRequestInspector_MissingStoreFailsAndCreatesNothing(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "missing.db")
	if _, err := NewOutstandingRefinementRequestInspector().FindOutstanding(context.Background(), path, "sess-1"); err == nil {
		t.Fatal("FindOutstanding() error = nil")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("store was created: %v", err)
	}
}

func storeDirectoryState(t *testing.T, dir string) map[string]int64 {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	state := make(map[string]int64, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		state[entry.Name()] = info.Size()<<20 ^ info.ModTime().UnixNano()
	}
	return state
}
