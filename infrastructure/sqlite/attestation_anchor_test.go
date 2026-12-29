package sqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/attestation"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/sqlite"
)

func TestSavePublishesAttestationAnchorAndRedeliveryDoesNotAddALine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)

	first := hookDeliveryTestEvent(t, "event-1", "session-1", "/repo", "/repo", "same body", "event_id:delivery-1")
	if err := events.Save(ctx, first); err != nil {
		t.Fatalf("Save(first) error = %v", err)
	}
	anchorPath := sqlite.AttestationAnchorPath(path)
	firstBody, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile(%s) after Save error = %v", anchorPath, err)
	}
	firstRecords, err := attestation.ParseAnchorFile(firstBody)
	if err != nil {
		t.Fatalf("ParseAnchorFile() after Save error = %v", err)
	}
	if len(firstRecords) != 1 {
		t.Fatalf("anchor records after Save = %d, want 1", len(firstRecords))
	}
	if firstRecords[0].Seq != 1 {
		t.Fatalf("anchor seq = %d, want 1", firstRecords[0].Seq)
	}

	db := openAttestationDB(t, path)
	defer func() { _ = db.Close() }()
	var head string
	if err := db.QueryRow(`SELECT head_sha256 FROM attestation_head WHERE singleton = 1`).Scan(&head); err != nil {
		t.Fatalf("read head: %v", err)
	}
	if !strings.EqualFold(firstRecords[0].Head, head) {
		t.Fatalf("anchor head = %q, store head = %q", firstRecords[0].Head, head)
	}

	retry := hookDeliveryTestEvent(t, "event-2", "session-1", "/repo", "/repo", "same body", "event_id:delivery-1")
	if err := events.Save(ctx, retry); err != nil {
		t.Fatalf("Save(retry) error = %v", err)
	}
	secondBody, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile after redelivery error = %v", err)
	}
	if string(secondBody) != string(firstBody) {
		t.Fatalf("redelivery changed anchor file:\n%s\nvs\n%s", secondBody, firstBody)
	}
}

func TestInspectAttestationAnchor_HealsMissingFileAndFailsOnTamper(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	prompt := model.EventOf(
		types.EventID("prompt-anchor"), types.EventKindPrompt,
		types.Client("cli"), types.Agent("codex"),
		types.SessionID("session-1"), types.Workspace("ws"),
		"anchor me",
		time.Date(2026, 8, 14, 18, 0, 0, 0, time.UTC),
	)
	if err := events.Save(ctx, prompt); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	database := sqlite.NewDatabase(path, onDiskSQLiteMigrations(t))
	inspector := sqlite.NewAttestationAnchorInspector(database)
	opts := application.AttestationAnchorInspectOptions{StorePath: path, OpenStore: true}

	anchorPath := sqlite.AttestationAnchorPath(path)
	if err := os.Remove(anchorPath); err != nil {
		t.Fatalf("Remove(%s) error = %v", anchorPath, err)
	}
	healed, err := inspector.InspectAttestationAnchor(ctx, opts)
	if err != nil {
		t.Fatalf("Inspect after missing file error = %v", err)
	}
	if !healed.Published || healed.Relation != string(attestation.AnchorMatches) {
		t.Fatalf("healed state = %+v, want published matches", healed)
	}
	if _, err := os.Stat(anchorPath); err != nil {
		t.Fatalf("healed file missing: %v", err)
	}

	original, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile original error = %v", err)
	}
	tampered := strings.Replace(string(original), healed.FileHead, strings.Repeat("ab", 32), 1)
	if tampered == string(original) {
		t.Fatal("failed to tamper file head")
	}
	if err := os.WriteFile(anchorPath, []byte(tampered), 0o600); err != nil {
		t.Fatalf("WriteFile tampered anchor: %v", err)
	}
	mismatch, err := inspector.InspectAttestationAnchor(ctx, opts)
	if err != nil {
		t.Fatalf("Inspect after file tamper error = %v", err)
	}
	if mismatch.Relation != string(attestation.AnchorMismatch) {
		t.Fatalf("file tamper relation = %q, want mismatch", mismatch.Relation)
	}

	if err := os.WriteFile(anchorPath, original, 0o600); err != nil {
		t.Fatalf("restore anchor: %v", err)
	}
	db := openAttestationDB(t, path)
	if _, err := db.Exec(`UPDATE attestation_head SET head_sha256 = ? WHERE singleton = 1`, strings.Repeat("cd", 32)); err != nil {
		t.Fatalf("tamper store head: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := inspector.InspectAttestationAnchor(ctx, opts); err == nil {
		t.Fatal("Inspect after store head tamper error = nil")
	}
}

func TestInspectAttestationAnchor_LargeStoreReadsFileOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	storePath := filepath.Join(dir, "not-a-store.db")
	record := attestation.AnchorRecord{
		Version:     attestation.AnchorFormatVersion,
		Seq:         3,
		Head:        attestation.GenesisHex(),
		PublishedAt: "2026-08-14T18:00:00Z",
	}
	line, err := attestation.FormatAnchorLine(record)
	if err != nil {
		t.Fatalf("FormatAnchorLine() error = %v", err)
	}
	if err := os.WriteFile(storePath+attestation.AnchorFileSuffix, append(line, '\n'), 0o600); err != nil {
		t.Fatalf("WriteFile sidecar: %v", err)
	}

	inspector := sqlite.NewAttestationAnchorInspector(nil)
	state, err := inspector.InspectAttestationAnchor(ctx, application.AttestationAnchorInspectOptions{
		StorePath: storePath,
		OpenStore: false,
	})
	if err != nil {
		t.Fatalf("Inspect(file-only) error = %v", err)
	}
	if state.Relation != "file_ok" || state.FileSeq != 3 {
		t.Fatalf("file-only state = %+v, want file_ok seq=3", state)
	}
	if _, err := os.Stat(storePath); !os.IsNotExist(err) {
		t.Fatalf("file-only inspect created or opened a store: %v", err)
	}
}

func TestPublishAttestationAnchor_DoesNotAppendConflictingHead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	prompt := model.EventOf(
		types.EventID("prompt-conflict"), types.EventKindPrompt,
		types.Client("cli"), types.Agent("codex"),
		types.SessionID("session-1"), types.Workspace("ws"),
		"conflict",
		time.Date(2026, 8, 14, 18, 30, 0, 0, time.UTC),
	)
	if err := events.Save(ctx, prompt); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	anchorPath := sqlite.AttestationAnchorPath(path)
	before, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile before: %v", err)
	}
	db := openAttestationDB(t, path)
	defer func() { _ = db.Close() }()
	if err := sqlite.PublishAttestationAnchorFromDB(ctx, db, path); err != nil {
		t.Fatalf("identical republish error = %v", err)
	}
	same, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile after republish: %v", err)
	}
	if string(same) != string(before) {
		t.Fatal("identical republish appended a line")
	}

	records, err := attestation.ParseAnchorFile(before)
	if err != nil {
		t.Fatalf("ParseAnchorFile: %v", err)
	}
	records[0].Head = strings.Repeat("ef", 32)
	line, err := attestation.FormatAnchorLine(records[0])
	if err != nil {
		t.Fatalf("FormatAnchorLine tampered: %v", err)
	}
	if err := os.WriteFile(anchorPath, append(line, '\n'), 0o600); err != nil {
		t.Fatalf("WriteFile conflict: %v", err)
	}
	if err := sqlite.PublishAttestationAnchorFromDB(ctx, db, path); err == nil {
		t.Fatal("PublishAttestationAnchorFromDB() error = nil for conflicting head")
	}
	after, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile after conflict: %v", err)
	}
	if strings.Count(string(after), "\n") != 1 {
		t.Fatalf("conflict publish changed line count: %q", after)
	}
}

func TestPublishAttestationAnchor_SerializesOutOfOrderSeqs(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "traceary.db.attest")
	head1 := attestation.GenesisHex()
	head2 := strings.Repeat("ab", 32)
	start := make(chan struct{})
	errCh := make(chan error, 2)
	go func() {
		<-start
		errCh <- sqlite.PublishAttestationAnchorForTest(path, attestation.AnchorRecord{
			Version: 1, Seq: 2, Head: head2, PublishedAt: "t2",
		})
	}()
	go func() {
		<-start
		errCh <- sqlite.PublishAttestationAnchorForTest(path, attestation.AnchorRecord{
			Version: 1, Seq: 1, Head: head1, PublishedAt: "t1",
		})
	}()
	close(start)
	var publishErrs int
	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			publishErrs++
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile after concurrent publish: %v", err)
	}
	records, err := attestation.ParseAnchorFile(body)
	if err != nil {
		t.Fatalf("ParseAnchorFile after concurrent out-of-order publish: %v\n%s", err, body)
	}
	if len(records) == 0 {
		t.Fatal("anchor file is empty after concurrent publish")
	}
	if records[len(records)-1].Seq == 2 && publishErrs == 0 && len(records) != 2 {
		t.Fatalf("records=%d publishErrs=%d, want either 2 lines or a refused earlier seq", len(records), publishErrs)
	}
}

func TestPublishAttestationAnchor_ReadsOnlyTheLastRecord(t *testing.T) {
	t.Parallel()
	head := strings.Repeat("ab", 32)
	line := func(seq int) string {
		return fmt.Sprintf(`{"v":1,"seq":%d,"head":"%s","at":"t"}`, seq, head) + "\n"
	}
	var history strings.Builder
	for seq := 1; seq <= 200; seq++ {
		history.WriteString(line(seq))
	}
	tests := []struct {
		name    string
		before  string
		appends bool
	}{
		{name: "no file content", before: "", appends: true},
		{name: "only a blank line", before: "\n", appends: true},
		{name: "history longer than the tail", before: history.String(), appends: true},
		{name: "an early line outside the tail is damaged", before: "damaged\n" + history.String(), appends: true},
		{name: "last line is damaged", before: history.String() + "damaged\n"},
		{name: "last line is incomplete", before: history.String() + strings.TrimSuffix(line(201), "\n")},
		{name: "last line is longer than the tail", before: line(1) + strings.Repeat("x", 5000) + "\n"},
		{name: "file is ahead", before: history.String() + line(500)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "traceary.db.attest")
			if err := os.WriteFile(path, []byte(tt.before), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			err := sqlite.PublishAttestationAnchorForTest(path, attestation.AnchorRecord{
				Version: 1, Seq: 300, Head: head, PublishedAt: "t",
			})
			if (err == nil) != tt.appends {
				t.Fatalf("publish error = %v, want append %v", err, tt.appends)
			}
			want := tt.before
			if tt.appends {
				want += line(300)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			if diff := cmp.Diff(want, string(after)); diff != "" {
				t.Fatalf("anchor file mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInspectAttestationAnchor_ReportsDamageThatPublishDoesNotRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, _ := newAttestationTestStore(t)
	line := `{"v":1,"seq":%d,"head":"` + strings.Repeat("ab", 32) + `","at":"t"}` + "\n"
	body := "damaged\n"
	for seq := 1; seq <= 200; seq++ {
		body += fmt.Sprintf(line, seq)
	}
	if err := os.WriteFile(sqlite.AttestationAnchorPath(path), []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	_, err := sqlite.NewAttestationAnchorInspector(nil).InspectAttestationAnchor(ctx, application.AttestationAnchorInspectOptions{StorePath: path})
	if err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("InspectAttestationAnchor() error = %v, want the damaged line reported", err)
	}
}

func TestInspectAttestationAnchor_ForgedBehindFileDoesNotHeal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	for i, id := range []string{"prompt-hist-1", "prompt-hist-2"} {
		event := model.EventOf(
			types.EventID(id), types.EventKindPrompt,
			types.Client("cli"), types.Agent("codex"),
			types.SessionID("session-1"), types.Workspace("ws"),
			id,
			time.Date(2026, 8, 14, 22, 0, i, 0, time.UTC),
		)
		if err := events.Save(ctx, event); err != nil {
			t.Fatalf("Save(%s) error = %v", id, err)
		}
	}
	anchorPath := sqlite.AttestationAnchorPath(path)
	before, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	records, err := attestation.ParseAnchorFile(before)
	if err != nil {
		t.Fatalf("ParseAnchorFile: %v", err)
	}
	if len(records) < 2 {
		t.Fatalf("records = %d, want >= 2", len(records))
	}
	forged := records[0]
	forged.Head = strings.Repeat("ab", 32)
	line, err := attestation.FormatAnchorLine(forged)
	if err != nil {
		t.Fatalf("FormatAnchorLine: %v", err)
	}
	if err := os.WriteFile(anchorPath, append(line, '\n'), 0o600); err != nil {
		t.Fatalf("WriteFile forged: %v", err)
	}

	inspector := sqlite.NewAttestationAnchorInspector(sqlite.NewDatabase(path, onDiskSQLiteMigrations(t)))
	state, err := inspector.InspectAttestationAnchor(ctx, application.AttestationAnchorInspectOptions{
		StorePath: path,
		OpenStore: true,
	})
	if err != nil {
		t.Fatalf("Inspect error = %v", err)
	}
	if state.Relation != string(attestation.AnchorMismatch) || state.Published {
		t.Fatalf("forged-behind state = %+v, want mismatch without publish", state)
	}
	after, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile after inspect: %v", err)
	}
	if strings.Count(string(after), "\n") != 1 {
		t.Fatalf("inspect appended onto a forged-behind file: %q", after)
	}
}

func TestInspectAttestationAnchor_GenuineBehindStillHeals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	for i, id := range []string{"prompt-behind-1", "prompt-behind-2"} {
		event := model.EventOf(
			types.EventID(id), types.EventKindPrompt,
			types.Client("cli"), types.Agent("codex"),
			types.SessionID("session-1"), types.Workspace("ws"),
			id,
			time.Date(2026, 8, 14, 22, 10, i, 0, time.UTC),
		)
		if err := events.Save(ctx, event); err != nil {
			t.Fatalf("Save(%s) error = %v", id, err)
		}
	}
	anchorPath := sqlite.AttestationAnchorPath(path)
	body, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	records, err := attestation.ParseAnchorFile(body)
	if err != nil {
		t.Fatalf("ParseAnchorFile: %v", err)
	}
	line, err := attestation.FormatAnchorLine(records[0])
	if err != nil {
		t.Fatalf("FormatAnchorLine: %v", err)
	}
	if err := os.WriteFile(anchorPath, append(line, '\n'), 0o600); err != nil {
		t.Fatalf("WriteFile prefix: %v", err)
	}

	inspector := sqlite.NewAttestationAnchorInspector(sqlite.NewDatabase(path, onDiskSQLiteMigrations(t)))
	state, err := inspector.InspectAttestationAnchor(ctx, application.AttestationAnchorInspectOptions{
		StorePath: path,
		OpenStore: true,
	})
	if err != nil {
		t.Fatalf("Inspect error = %v", err)
	}
	if !state.Published || state.Relation != string(attestation.AnchorMatches) || state.StoreSeq != 2 {
		t.Fatalf("genuine-behind state = %+v, want published matches seq=2", state)
	}
}

func TestInspectAttestationAnchor_UsesVerifiedHeadNotALaterUpdate(t *testing.T) {
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	prompt := model.EventOf(
		types.EventID("prompt-snapshot"), types.EventKindPrompt,
		types.Client("cli"), types.Agent("codex"),
		types.SessionID("session-1"), types.Workspace("ws"),
		"snapshot",
		time.Date(2026, 8, 14, 22, 20, 0, 0, time.UTC),
	)
	if err := events.Save(ctx, prompt); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	anchorPath := sqlite.AttestationAnchorPath(path)
	before, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	verified, err := attestation.ParseAnchorFile(before)
	if err != nil {
		t.Fatalf("ParseAnchorFile: %v", err)
	}
	if err := os.Remove(anchorPath); err != nil {
		t.Fatalf("Remove sidecar: %v", err)
	}
	garbage := strings.Repeat("cd", 32)
	sqlite.SetAfterVerifiedAttestationSnapshotForTest(func(_ context.Context, db *sql.DB) {
		if _, err := db.Exec(`UPDATE attestation_head SET head_sha256 = ? WHERE singleton = 1`, garbage); err != nil {
			t.Errorf("tamper head after snapshot: %v", err)
		}
	})
	t.Cleanup(func() { sqlite.SetAfterVerifiedAttestationSnapshotForTest(nil) })

	inspector := sqlite.NewAttestationAnchorInspector(sqlite.NewDatabase(path, onDiskSQLiteMigrations(t)))
	state, err := inspector.InspectAttestationAnchor(ctx, application.AttestationAnchorInspectOptions{
		StorePath: path,
		OpenStore: true,
	})
	if err != nil {
		t.Fatalf("Inspect error = %v", err)
	}
	if state.StoreHead != verified[0].Head || state.Relation != string(attestation.AnchorMatches) {
		t.Fatalf("state = %+v, want verified head %q", state, verified[0].Head)
	}
	after, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile published: %v", err)
	}
	published, err := attestation.ParseAnchorFile(after)
	if err != nil {
		t.Fatalf("ParseAnchorFile published: %v", err)
	}
	if published[len(published)-1].Head != verified[0].Head {
		t.Fatalf("published head = %q, want verified %q", published[len(published)-1].Head, verified[0].Head)
	}
}

func TestInspectAttestationAnchor_UsesStorePathNotInspectorDefault(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pathA, eventsA := newAttestationTestStore(t)
	prompt := model.EventOf(
		types.EventID("prompt-a"), types.EventKindPrompt,
		types.Client("cli"), types.Agent("codex"),
		types.SessionID("session-a"), types.Workspace("ws"),
		"store A",
		time.Date(2026, 8, 14, 21, 0, 0, 0, time.UTC),
	)
	if err := eventsA.Save(ctx, prompt); err != nil {
		t.Fatalf("Save(A) error = %v", err)
	}
	pathB, _ := newAttestationTestStore(t)
	if err := os.Remove(sqlite.AttestationAnchorPath(pathB)); err != nil && !os.IsNotExist(err) {
		t.Fatalf("Remove B sidecar: %v", err)
	}

	inspector := sqlite.NewAttestationAnchorInspector(sqlite.NewDatabase(pathA, onDiskSQLiteMigrations(t)))
	state, err := inspector.InspectAttestationAnchor(ctx, application.AttestationAnchorInspectOptions{
		StorePath: pathB,
		OpenStore: true,
	})
	if err != nil {
		t.Fatalf("Inspect(B via A inspector) error = %v", err)
	}
	if state.StoreSeq != 0 {
		t.Fatalf("StoreSeq = %d, want B genesis 0 (not A's head)", state.StoreSeq)
	}
	if state.StoreHead != attestation.GenesisHex() {
		t.Fatalf("StoreHead = %q, want genesis", state.StoreHead)
	}
	bBody, err := os.ReadFile(sqlite.AttestationAnchorPath(pathB))
	if err != nil {
		t.Fatalf("ReadFile B sidecar: %v", err)
	}
	bRecords, err := attestation.ParseAnchorFile(bBody)
	if err != nil {
		t.Fatalf("ParseAnchorFile B: %v", err)
	}
	if len(bRecords) != 1 || bRecords[0].Seq != 0 || !strings.EqualFold(bRecords[0].Head, attestation.GenesisHex()) {
		t.Fatalf("B sidecar = %#v, want genesis only", bRecords)
	}
}

func TestConcurrentSavesKeepValidAnchorHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	errCh := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			event := model.EventOf(
				types.EventID(fmt.Sprintf("prompt-anchor-%d", i)), types.EventKindPrompt,
				types.Client("cli"), types.Agent("codex"),
				types.SessionID("session-1"), types.Workspace("ws"),
				fmt.Sprintf("body %d", i),
				time.Date(2026, 8, 14, 21, 0, i+1, 0, time.UTC),
			)
			errCh <- events.Save(ctx, event)
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("Save() error = %v", err)
		}
	}
	body, err := os.ReadFile(sqlite.AttestationAnchorPath(path))
	if err != nil {
		t.Fatalf("ReadFile sidecar: %v", err)
	}
	if _, err := attestation.ParseAnchorFile(body); err != nil {
		t.Fatalf("ParseAnchorFile after concurrent Save: %v\n%s", err, body)
	}
}

func TestCompactKeepsAttestationAnchorSidecar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path, events := newAttestationTestStore(t)
	first := hookPromptAt(t, "evt-anchor-1", "session-dup", "same prompt", time.Date(2026, 8, 14, 19, 0, 0, 0, time.UTC), "event_id:a1")
	second := hookPromptAt(t, "evt-anchor-2", "session-dup", "same prompt", time.Date(2026, 8, 14, 19, 0, 1, 0, time.UTC), "event_id:a2")
	if err := events.Save(ctx, first); err != nil {
		t.Fatalf("Save(first) error = %v", err)
	}
	if err := events.Save(ctx, second); err != nil {
		t.Fatalf("Save(second) error = %v", err)
	}
	anchorPath := sqlite.AttestationAnchorPath(path)
	if _, err := os.Stat(anchorPath); err != nil {
		t.Fatalf("Stat before compact: %v", err)
	}

	svc := usecase.NewStoreCompactionUsecase(
		path,
		&sqlite.CompactionFileJournal{Dir: filepath.Join(t.TempDir(), "journal")},
		sqlite.SQLiteCompactionBuilder{},
		sqlite.StoreReplacementFiles{CallerHoldsExclusiveLease: true},
		sqlite.StoreLeaseCoordinator{},
	)
	if _, err := svc.Compact(ctx, application.CompactInput{
		Source: path,
	}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	after, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatalf("ReadFile after compact: %v", err)
	}
	if len(after) == 0 {
		t.Fatal("compact removed the attestation sidecar")
	}
	if _, err := attestation.ParseAnchorFile(after); err != nil {
		t.Fatalf("ParseAnchorFile after compact: %v", err)
	}

	db := openAttestationDB(t, path)
	defer func() { _ = db.Close() }()
	if err := sqlite.VerifyAttestationChain(ctx, db); err != nil {
		t.Fatalf("VerifyAttestationChain after compact: %v", err)
	}
	if err := (sqlite.SQLiteCompactionBuilder{}).VerifyPair(ctx, path, path); err != nil {
		t.Fatalf("VerifyPair(source, source) after compact: %v", err)
	}
}
