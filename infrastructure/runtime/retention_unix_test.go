//go:build darwin || linux

package runtime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	app "github.com/duck8823/traceary/application/runtime"
	domain "github.com/duck8823/traceary/domain/runtime"
	infra "github.com/duck8823/traceary/infrastructure/runtime"
)

// retentionFixture is a store holding one registered profile plus a launch
// record template taken from a real write, so seeded history stays canonical.
type retentionFixture struct {
	root       string
	store      *infra.ExecutionStore
	descriptor domain.LaunchDescriptor
	template   map[string]any
}

func newRetentionFixture(t *testing.T) retentionFixture {
	t.Helper()
	_, descriptor, _ := ptyFixture(t)
	root := daemonRoot(t)
	store, err := infra.NewExecutionStore(root, infra.MaxRegistryBytes)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = store.RegisterProfile(ctx, descriptor.Snapshot().Profile); err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveLaunch(ctx, descriptor.Snapshot()); err != nil {
		t.Fatal(err)
	}
	doc := readJSON(t, filepath.Join(root, "execution.json"))
	template := doc["launches"].([]any)[0].(map[string]any)
	return retentionFixture{root: root, store: store, descriptor: descriptor, template: template}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err = decoder.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func writeJSON(t *testing.T, path string, doc any) []byte {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return data
}

func seededRun(i int) string { return fmt.Sprintf("%032x", i+1) }

// seed replaces the launch history with one record per state, oldest first.
func (f retentionFixture) seed(t *testing.T, states []domain.RunState) {
	t.Helper()
	path := filepath.Join(f.root, "execution.json")
	doc := readJSON(t, path)
	launches := make([]any, 0, len(states))
	for i, state := range states {
		record := map[string]any{}
		for k, v := range f.template {
			record[k] = v
		}
		identity := map[string]any{"run": seededRun(i), "generation": fmt.Sprintf("%032x", i+1<<40), "epoch": f.template["identity"].(map[string]any)["epoch"]}
		record["identity"] = identity
		record["state"] = string(state)
		record["pid"], record["exit_code"] = 0, 0
		if state != domain.RunReserved {
			record["pid"] = 100 + i
		}
		launches = append(launches, record)
	}
	doc["launches"] = launches
	doc["revision"] = len(states) + 1
	writeJSON(t, path, doc)
}

func (f retentionFixture) next(t *testing.T, i int) domain.RunSnapshot {
	t.Helper()
	snapshot := f.descriptor.Snapshot()
	descriptor, err := domain.LaunchDescriptorOf(domain.LaunchIdentity{Run: seededRun(i), Generation: fmt.Sprintf("%032x", i+1<<40), Epoch: snapshot.Identity.Epoch}, snapshot.Target, snapshot.Profile)
	if err != nil {
		t.Fatal(err)
	}
	return descriptor.Snapshot()
}

func repeatState(state domain.RunState, n int) []domain.RunState {
	states := make([]domain.RunState, n)
	for i := range states {
		states[i] = state
	}
	return states
}

func runIDs(t *testing.T, store *infra.ExecutionStore) []string {
	t.Helper()
	launches, err := store.ListLaunches(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(launches))
	for _, l := range launches {
		ids = append(ids, l.Identity.Run)
	}
	return ids
}

func TestExecutionRetentionRetiresOnlySettledUnreferencedLaunches(t *testing.T) {
	ctx := context.Background()
	t.Run("a full settled history admits the next launch by a recorded retirement", func(t *testing.T) {
		f := newRetentionFixture(t)
		total := domain.MaxRetainedLaunchRecords
		f.seed(t, repeatState(domain.RunExited, total))
		if err := f.store.ReserveLaunch(ctx, f.next(t, total)); err != nil {
			t.Fatal(err)
		}
		doc := readJSON(t, filepath.Join(f.root, "execution.json"))
		got := map[string]any{"version": doc["version"], "retired": doc["retired"], "launches": len(doc["launches"].([]any))}
		want := map[string]any{"version": json.Number("2"), "retired": map[string]any{"retired": json.Number("1"), "revision": json.Number(fmt.Sprint(total + 2))}, "launches": total}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("retention summary mismatch (-want +got):\n%s", diff)
		}
		// A fresh store reloads the same retained history.
		reopened, err := infra.OpenExecutionStore(f.root, infra.MaxRegistryBytes)
		if err != nil {
			t.Fatal(err)
		}
		ids := runIDs(t, reopened)
		if ids[0] != seededRun(1) || ids[len(ids)-1] != seededRun(total) {
			t.Fatalf("oldest settled launch was not the one retired: first=%s last=%s", ids[0], ids[len(ids)-1])
		}
		// The offline audit surfaces the retirement instead of hiding it.
		audit, err := infra.OpenMetadataStore(f.root, infra.MaxRegistryBytes)
		if err != nil {
			t.Fatal(err)
		}
		export, err := audit.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if export.RetiredRuns != 1 || len(export.Runs) != total {
			t.Fatalf("audit export retired=%d runs=%d", export.RetiredRuns, len(export.Runs))
		}
	})
	t.Run("live and uncertain launches are never retired", func(t *testing.T) {
		f := newRetentionFixture(t)
		total := domain.MaxRetainedLaunchRecords
		states := repeatState(domain.RunExited, total)
		states[0], states[1] = domain.RunLive, domain.RunReserved
		f.seed(t, states)
		if err := f.store.ReserveLaunch(ctx, f.next(t, total)); err != nil {
			t.Fatal(err)
		}
		ids := runIDs(t, f.store)
		if diff := cmp.Diff([]string{seededRun(0), seededRun(1), seededRun(3)}, ids[:3]); diff != "" {
			t.Fatalf("retirement touched an unsettled launch (-want +got):\n%s", diff)
		}
	})
	t.Run("an exited but publication-uncertain launch is never retired", func(t *testing.T) {
		f := newRetentionFixture(t)
		total := domain.MaxRetainedLaunchRecords
		f.seed(t, repeatState(domain.RunExited, total))
		path := filepath.Join(f.root, "execution.json")
		doc := readJSON(t, path)
		doc["launches"].([]any)[0].(map[string]any)["publication_uncertain"] = true
		writeJSON(t, path, doc)
		if err := f.store.ReserveLaunch(ctx, f.next(t, total)); err != nil {
			t.Fatal(err)
		}
		launches, err := f.store.ListLaunches(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := []any{launches[0].Identity.Run, launches[0].PublicationUncertain, launches[1].Identity.Run}
		if diff := cmp.Diff([]any{seededRun(0), true, seededRun(2)}, got); diff != "" {
			t.Fatalf("retirement touched a publication-uncertain launch (-want +got):\n%s", diff)
		}
	})
	t.Run("a settled launch referenced by a control receipt group is kept", func(t *testing.T) {
		f := newRetentionFixture(t)
		total := domain.MaxRetainedLaunchRecords
		f.seed(t, repeatState(domain.RunExited, total))
		reserveDeliveredControl(t, f.store, f.next(t, 0), "keep")
		if err := f.store.ReserveLaunch(ctx, f.next(t, total)); err != nil {
			t.Fatal(err)
		}
		ids := runIDs(t, f.store)
		if diff := cmp.Diff([]string{seededRun(0), seededRun(2)}, ids[:2]); diff != "" {
			t.Fatalf("referenced launch was retired (-want +got):\n%s", diff)
		}
	})
	t.Run("too many concurrent unsettled launches are still rejected without eviction", func(t *testing.T) {
		f := newRetentionFixture(t)
		f.seed(t, repeatState(domain.RunLive, domain.MaxLaunchRequests))
		path := filepath.Join(f.root, "execution.json")
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.store.ReserveLaunch(ctx, f.next(t, domain.MaxLaunchRequests)); !errors.Is(err, domain.ErrLimit) {
			t.Fatalf("unsettled overflow: %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("rejected admission changed stored launches")
		}
	})
	t.Run("more sequential settled launches than the request bound succeed", func(t *testing.T) {
		f := newRetentionFixture(t)
		f.seed(t, repeatState(domain.RunExited, domain.MaxLaunchRequests))
		for i := domain.MaxLaunchRequests; i < domain.MaxLaunchRequests+4; i++ {
			snapshot := f.next(t, i)
			if err := f.store.ReserveLaunch(ctx, snapshot); err != nil {
				t.Fatalf("launch %d: %v", i, err)
			}
			descriptor, err := domain.LaunchDescriptorOf(snapshot.Identity, snapshot.Target, snapshot.Profile)
			if err != nil {
				t.Fatal(err)
			}
			if err = descriptor.Started(1000 + i); err != nil {
				t.Fatal(err)
			}
			if err = descriptor.Exit(0); err != nil {
				t.Fatal(err)
			}
			if err = f.store.SaveLaunch(ctx, descriptor.Snapshot()); err != nil {
				t.Fatal(err)
			}
		}
		if got := len(runIDs(t, f.store)); got != domain.MaxLaunchRequests+4 {
			t.Fatalf("retained launches = %d", got)
		}
	})
}

func reserveDeliveredControl(t *testing.T, store *infra.ExecutionStore, snapshot domain.RunSnapshot, id string) {
	t.Helper()
	ctx := context.Background()
	selection := app.OutputSelection{Identity: snapshot.Identity, Worktree: snapshot.Target.Worktree().ID(), Profile: snapshot.Profile.ID()}
	state := domain.ControlSnapshot{Identity: snapshot.Identity, Intent: domain.ControlIntentState{RequestID: id, Kind: domain.ControlInput, ManualTerminal: true, InputBytes: 5}, Outcome: domain.ControlPending}
	pending, err := domain.ControlReceiptFrom(state)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ReserveControl(ctx, selection, pending); err != nil {
		t.Fatal(err)
	}
	state.Outcome, state.WrittenBytes = domain.ControlDelivered, 5
	delivered, err := domain.ControlReceiptFrom(state)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveControl(ctx, selection, delivered); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionRetentionSummaryIsBoundToItsVersion(t *testing.T) {
	f := newRetentionFixture(t)
	path := filepath.Join(f.root, "execution.json")
	base := readJSON(t, path)
	for name, mutate := range map[string]func(map[string]any){
		"version 2 without a summary":          func(d map[string]any) { d["version"] = 2 },
		"version 1 with a summary":             func(d map[string]any) { d["retired"] = map[string]any{"retired": 1, "revision": 1} },
		"summary exceeding consumed revisions": func(d map[string]any) { d["version"], d["retired"] = 2, map[string]any{"retired": 99, "revision": 1} },
		"summary revision beyond document":     func(d map[string]any) { d["version"], d["retired"] = 2, map[string]any{"retired": 1, "revision": 99} },
		"future version":                       func(d map[string]any) { d["version"] = 3 },
		"zero retired count with a summary":    func(d map[string]any) { d["version"], d["retired"] = 2, map[string]any{"retired": 0, "revision": 1} },
	} {
		t.Run(name, func(t *testing.T) {
			doc := map[string]any{}
			for k, v := range base {
				doc[k] = v
			}
			mutate(doc)
			body := writeJSON(t, path, doc)
			if _, err := f.store.ListLaunches(context.Background()); err == nil {
				t.Fatal("inconsistent retention metadata accepted")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(body, after) {
				t.Fatal("refusal repaired the document")
			}
		})
	}
}

func TestControlRetentionRetiresOnlyTerminalGroupsOfSettledRuns(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		outcome   domain.ControlOutcome
		liveFirst bool
		wantErr   error
		wantFirst []string
	}{
		"terminal groups are retired":                     {outcome: domain.ControlDelivered, wantFirst: []string{seededRun(1), seededRun(2)}},
		"pending receipts are never lost":                 {outcome: domain.ControlPending, wantErr: domain.ErrLimit},
		"a terminal group of a live run is never retired": {outcome: domain.ControlDelivered, liveFirst: true, wantFirst: []string{seededRun(0), seededRun(2)}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRetentionFixture(t)
			states := repeatState(domain.RunExited, domain.MaxLaunchRequests+1)
			if tc.liveFirst {
				states[0] = domain.RunLive
			}
			f.seed(t, states)
			reserveDeliveredControl(t, f.store, f.next(t, 0), "template")
			path := filepath.Join(f.root, "receipts.json")
			doc := readJSON(t, path)
			template := doc["runs"].([]any)[0].(map[string]any)
			runs := make([]any, 0, domain.MaxLaunchRequests)
			for i := range domain.MaxLaunchRequests {
				snapshot := f.next(t, i)
				group := map[string]any{"receipts": []any{}}
				selection := map[string]any{}
				for k, v := range template["selection"].(map[string]any) {
					selection[k] = v
				}
				selection["run"], selection["generation"] = snapshot.Identity.Run, snapshot.Identity.Generation
				group["selection"] = selection
				receipt := map[string]any{}
				for k, v := range template["receipts"].([]any)[0].(map[string]any) {
					receipt[k] = v
				}
				receipt["outcome"] = string(tc.outcome)
				if tc.outcome == domain.ControlPending {
					receipt["written_bytes"] = "0"
				}
				group["receipts"] = []any{receipt}
				runs = append(runs, group)
			}
			doc["runs"], doc["revision"] = runs, domain.MaxLaunchRequests+1
			before := writeJSON(t, path, doc)
			err := func() error {
				snapshot := f.next(t, domain.MaxLaunchRequests)
				selection := app.OutputSelection{Identity: snapshot.Identity, Worktree: snapshot.Target.Worktree().ID(), Profile: snapshot.Profile.ID()}
				receipt, err := domain.ControlReceiptFrom(domain.ControlSnapshot{Identity: snapshot.Identity, Intent: domain.ControlIntentState{RequestID: "new", Kind: domain.ControlInput, ManualTerminal: true, InputBytes: 5}, Outcome: domain.ControlPending})
				if err != nil {
					t.Fatal(err)
				}
				return f.store.ReserveControl(ctx, selection, receipt)
			}()
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("reserve control: %v", err)
			}
			after := readJSON(t, path)
			if tc.wantErr != nil {
				raw, _ := os.ReadFile(path)
				if !bytes.Equal(before, raw) {
					t.Fatal("rejected control changed receipts")
				}
				return
			}
			groups := after["runs"].([]any)
			first := []string{}
			for _, group := range groups[:2] {
				first = append(first, group.(map[string]any)["selection"].(map[string]any)["run"].(string))
			}
			got := map[string]any{"version": after["version"], "retired": after["retired"].(map[string]any)["retired"], "first": first}
			want := map[string]any{"version": json.Number("2"), "retired": json.Number("1"), "first": tc.wantFirst}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatalf("control retention mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLifecycleRetentionRetiresOnlyPreviousEpochTerminalShutdowns(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		outcome      string
		currentEpoch bool
		wantErr      error
	}{
		"previous terminal shutdowns are retired":         {outcome: "draining"},
		"unknown outcomes are never lost":                 {outcome: "unknown", wantErr: domain.ErrLimit},
		"current-epoch terminal shutdowns are never lost": {outcome: "draining", currentEpoch: true, wantErr: domain.ErrLimit},
	} {
		t.Run(name, func(t *testing.T) {
			root := daemonRoot(t)
			store, err := infra.NewExecutionStore(root, infra.MaxRegistryBytes)
			if err != nil {
				t.Fatal(err)
			}
			old, current := strings.Repeat("a", 32), strings.Repeat("d", 32)
			if _, err = store.RecordEpochStart(ctx, old); err != nil {
				t.Fatal(err)
			}
			binding, err := domain.ShutdownBindingFrom(domain.ShutdownBindingState{Epoch: old, PreviewID: strings.Repeat("b", 32), RosterDigest: strings.Repeat("c", 64)})
			if err != nil {
				t.Fatal(err)
			}
			if err = store.ReserveShutdown(ctx, binding); err != nil {
				t.Fatal(err)
			}
			if _, err = store.RecordEpochStart(ctx, current); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "lifecycle.json")
			doc := readJSON(t, path)
			template := doc["shutdowns"].([]any)[0].(map[string]any)
			shutdowns := make([]any, 0, domain.MaxLaunchRequests)
			for i := range domain.MaxLaunchRequests {
				record := map[string]any{"outcome": tc.outcome, "closed_terminals": template["closed_terminals"]}
				b := map[string]any{}
				for k, v := range template["binding"].(map[string]any) {
					b[k] = v
				}
				b["preview_id"] = fmt.Sprintf("%032x", i+1)
				if tc.currentEpoch {
					b["epoch"] = current
				}
				record["binding"] = b
				shutdowns = append(shutdowns, record)
			}
			doc["shutdowns"] = shutdowns
			before := writeJSON(t, path, doc)
			next, err := domain.ShutdownBindingFrom(domain.ShutdownBindingState{Epoch: current, PreviewID: strings.Repeat("e", 32), RosterDigest: strings.Repeat("c", 64)})
			if err != nil {
				t.Fatal(err)
			}
			if err = store.ReserveShutdown(ctx, next); !errors.Is(err, tc.wantErr) {
				t.Fatalf("reserve shutdown: %v", err)
			}
			if tc.wantErr != nil {
				raw, _ := os.ReadFile(path)
				if !bytes.Equal(before, raw) {
					t.Fatal("rejected shutdown changed lifecycle")
				}
				return
			}
			snapshot, err := store.ReadLifecycle(ctx)
			if err != nil {
				t.Fatal(err)
			}
			after := readJSON(t, path)
			got := map[string]any{"version": after["version"], "retired": after["retired"].(map[string]any)["retired"], "shutdowns": len(snapshot.Shutdowns), "first": snapshot.Shutdowns[0].Binding.PreviewID}
			want := map[string]any{"version": json.Number("2"), "retired": json.Number("1"), "shutdowns": domain.MaxLaunchRequests, "first": fmt.Sprintf("%032x", 2)}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatalf("lifecycle retention mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
