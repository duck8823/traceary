package cli_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"time"

	_ "modernc.org/sqlite"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
	sqliteinfra "github.com/duck8823/traceary/infrastructure/sqlite"
	cli "github.com/duck8823/traceary/presentation/cli"
)

type consolidationRequestUsecaseStub struct {
	err      error
	calls    int
	recorded usecase.ConsolidationRequestRecorded
}

func (s *consolidationRequestUsecaseStub) Record(context.Context, usecase.ConsolidationRequestInput) (usecase.ConsolidationRequestRecorded, error) {
	s.calls++
	return s.recorded, s.err
}

func (s *consolidationRequestUsecaseStub) RecordRefineOutcome(context.Context, model.ConsolidationRefineStamp) (bool, error) {
	return false, nil
}

func (s *consolidationRequestUsecaseStub) ClaimCodexPrompt(context.Context, types.SessionID) (types.Optional[*model.CodexPromptClaim], error) {
	return types.None[*model.CodexPromptClaim](), s.err
}

func (s *consolidationRequestUsecaseStub) ReleaseCodexPrompt(context.Context, types.ConsolidationPromptRequestID, types.ConsolidationPromptClaimToken) error {
	return s.err
}
func (s *consolidationRequestUsecaseStub) ConfirmCodexPrompt(context.Context, types.ConsolidationPromptRequestID, types.ConsolidationPromptClaimToken) error {
	return s.err
}

type latestEventOrderStub struct {
	id   types.EventID
	err  error
	none bool
}

func (s *latestEventOrderStub) EarliestEventID(context.Context, types.SessionID) (types.Optional[types.EventID], error) {
	return types.None[types.EventID](), nil
}

func (s *latestEventOrderStub) LatestEventID(context.Context, types.SessionID) (types.Optional[types.EventID], error) {
	if s.err != nil {
		return types.None[types.EventID](), s.err
	}
	if s.none {
		return types.None[types.EventID](), nil
	}
	return types.Some(s.id), nil
}

func (s *latestEventOrderStub) FindEventSessionID(context.Context, types.EventID) (types.Optional[types.SessionID], error) {
	return types.None[types.SessionID](), nil
}

func (s *latestEventOrderStub) EventIsStrictlyAfter(context.Context, types.EventID, types.EventID) (bool, error) {
	return false, nil
}

func TestHookTranscript_ConsolidationRequestLedger(t *testing.T) {
	const sessionID = "sess-ledger"

	t.Run("a due stop writes exactly one consolidation_requests row", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		code, _ := fx.runTranscript(t, "first")
		if code != 2 {
			t.Fatalf("exit = %d, want 2", code)
		}
		row := mustConsolidationRow(t, fx.dbPath, sessionID)
		if row.delivery != "stop_exit_2" || row.reRequest != 0 || row.signal != "work" {
			t.Fatalf("row = %+v", row)
		}
		if row.threshold != 20 || row.pressure < 20 {
			t.Fatalf("pressure/threshold = %d/%d", row.pressure, row.threshold)
		}
		if row.atEventID != queryLatestEventID(t, fx.dbPath, sessionID) {
			t.Fatalf("at_event_id = %s, want latest %s", row.atEventID, queryLatestEventID(t, fx.dbPath, sessionID))
		}
		if countConsolidationRequests(t, fx.dbPath) != 1 {
			t.Fatalf("rows = %d, want 1", countConsolidationRequests(t, fx.dbPath))
		}
	})

	t.Run("redelivering the same stop is suppressed and inserts no second row", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		fx.order = &latestEventOrderStub{id: "evt-start"}
		if code, _ := fx.runTranscript(t, "one"); code != 2 {
			t.Fatalf("first exit = %d", code)
		}
		code, message := fx.runTranscript(t, "two")
		if code != 0 {
			t.Fatalf("second exit = %d, want 0; %s", code, message)
		}
		if strings.Contains(message, "unrefined material") {
			t.Fatalf("second stop emitted a reason: %q", message)
		}
		if got := countConsolidationRequests(t, fx.dbPath); got != 1 {
			t.Fatalf("rows = %d, want 1", got)
		}
	})

	t.Run("a second due stop inside the cadence window exits 0 and inserts no row", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		if code, _ := fx.runTranscript(t, "one"); code != 2 {
			t.Fatalf("first exit = %d", code)
		}
		code, message := fx.runTranscript(t, "two")
		if code != 0 {
			t.Fatalf("second exit = %d, want 0; %s", code, message)
		}
		if strings.Contains(message, "unrefined material") {
			t.Fatalf("second stop emitted a reason: %q", message)
		}
		if got := countConsolidationRequests(t, fx.dbPath); got != 1 {
			t.Fatalf("rows = %d, want 1", got)
		}
	})

	t.Run("a due stop after the cadence window inserts a second row", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		if code, _ := fx.runTranscript(t, "one"); code != 2 {
			t.Fatalf("first exit = %d", code)
		}
		seedTranscriptsAfterNow(t, fx.dbPath, fx.eventDS, sessionID, "evt-gap", 8)
		if code, _ := fx.runTranscript(t, "after-window"); code != 2 {
			t.Fatalf("after cadence exit = %d, want 2", code)
		}
		if got := countConsolidationRequests(t, fx.dbPath); got != 2 {
			t.Fatalf("rows = %d, want 2", got)
		}
	})

	t.Run("a cadence lookup failure exits 0 without asking", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		fx.pressureUC = &consolidationPressureStub{err: errors.New("locked")}
		code, message := fx.runTranscript(t, "one")
		if code != 0 {
			t.Fatalf("exit = %d, want 0; %s", code, message)
		}
		if strings.Contains(message, "unrefined material") {
			t.Fatalf("unexpected reason: %q", message)
		}
	})

	t.Run("a due stop after the request was accepted marks re_request=0", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		if code, _ := fx.runTranscript(t, "one"); code != 2 {
			t.Fatalf("first exit = %d", code)
		}
		coversTo := queryLatestEventID(t, fx.dbPath, sessionID)
		refineSession(t, fx, sessionID, coversTo)
		fx.pressureUC = &consolidationPressureStub{
			result: usecase.ConsolidationPressureResult{Commands: 20, Due: true},
		}
		if code, _ := fx.runTranscript(t, "two"); code != 2 {
			t.Fatalf("second exit = %d", code)
		}
		rows := listConsolidationRequests(t, fx.dbPath)
		if len(rows) != 2 {
			t.Fatalf("rows = %+v, want 2", rows)
		}
		if rows[1].reRequest != 0 {
			t.Fatalf("second re_request = %d, want 0", rows[1].reRequest)
		}
	})

	t.Run("a ledger insert failure still exits 2", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		fx.request = &consolidationRequestUsecaseStub{err: errors.New("insert failed")}
		code, message := fx.runTranscript(t, "one")
		if code != 2 {
			t.Fatalf("exit = %d, want 2; %s", code, message)
		}
		if countConsolidationRequests(t, fx.dbPath) != 0 {
			t.Fatal("ledger wrote rows on insert failure")
		}
	})

	t.Run("a latest-event lookup failure still exits 2", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		fx.order = &latestEventOrderStub{err: errors.New("locked")}
		code, message := fx.runTranscript(t, "one")
		if code != 2 {
			t.Fatalf("exit = %d, want 2; %s", code, message)
		}
		if countConsolidationRequests(t, fx.dbPath) != 0 {
			t.Fatal("ledger wrote rows on lookup failure")
		}
	})

	t.Run("consolidation still exits 2 when the request usecase is not configured", func(t *testing.T) {
		fx := newConsolidationHookFixture(t, sessionID)
		fx.omitRequest = true
		code, message := fx.runTranscript(t, "one")
		if code != 2 {
			t.Fatalf("exit = %d, want 2; %s", code, message)
		}
	})
}

func TestCodexPromptOnlyStopNeverReplacesPrimaryArtifactOnHandoffFailure(t *testing.T) {
	cases := []struct {
		name      string
		configure func(*consolidationHookFixture)
	}{
		{name: "ledger usecase failure", configure: func(fx *consolidationHookFixture) {
			fx.request = &consolidationRequestUsecaseStub{err: errors.New("ledger unavailable")}
		}},
		{name: "duplicate persistence", configure: func(fx *consolidationHookFixture) { fx.request = &consolidationRequestUsecaseStub{} }},
		{name: "latest event lookup failure", configure: func(fx *consolidationHookFixture) {
			fx.order = &latestEventOrderStub{err: errors.New("latest unavailable")}
		}},
		{name: "request usecase unavailable", configure: func(fx *consolidationHookFixture) { fx.omitRequest = true }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			fx := newConsolidationHookFixture(t, "sess-codex-stop-"+strings.ReplaceAll(tt.name, " ", "-"))
			writeConsolidationConfig(t, os.Getenv("HOME"), `{"min_commands":20,"stop_cadence":8,"codex_prompt_only":true}`)
			tt.configure(fx)
			code, stderr := fx.runTranscriptClient(t, "codex", "primary Stop artifact")
			if code != 0 || stderr != "" {
				t.Fatalf("Stop = %d/%q, want success with clean primary artifact", code, stderr)
			}
		})
	}
}

func TestCodexPromptOnlyConsolidationDelivery(t *testing.T) {
	fx := newConsolidationHookFixture(t, "sess-codex-prompt-only")
	writeConsolidationConfig(t, os.Getenv("HOME"), `{"min_commands":20,"stop_cadence":8,"codex_prompt_only":true}`)
	if code, message := fx.runTranscriptClient(t, "codex", "terminal artifact"); code != 0 || message != "" {
		t.Fatalf("prompt-only Stop = %d/%q, want success without replacement output", code, message)
	}
	row := mustConsolidationRow(t, fx.dbPath, fx.sessionID)
	if row.delivery != "none" {
		t.Fatalf("delivery = %q, want none pending", row.delivery)
	}

	root := cli.NewRootCLI(cli.WithStoreManagement(fx.storeUC), cli.WithEvent(fx.eventUC), cli.WithConsolidationRequest(fx.requestUC), cli.WithDatabasePathSetter(fx.db.SetPath)).Command()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetIn(strings.NewReader(`{"session_id":"` + fx.sessionID + `","cwd":"/tmp","prompt":"ordinary prompt body"}`))
	root.SetArgs([]string{"hook", "prompt", "codex", "--db-path", fx.dbPath})
	if err := root.Execute(); err != nil {
		t.Fatalf("prompt error = %v", err)
	}
	got := decodeContextEnvelope(t, out.String(), "UserPromptSubmit")
	if !strings.Contains(got, "traceary session refine") || strings.Contains(got, "ordinary prompt body") || strings.Contains(got, "terminal artifact") {
		t.Fatalf("prompt output must be bounded action only: %q", got)
	}
	out.Reset()
	root.SetIn(strings.NewReader(`{"session_id":"` + fx.sessionID + `","cwd":"/tmp","prompt":"next"}`))
	if err := root.Execute(); err != nil {
		t.Fatalf("second prompt error = %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("second prompt duplicated delivery: %q", out.String())
	}
	if countConsolidationRequests(t, fx.dbPath) != 1 {
		t.Fatalf("rows = %d, want 1", countConsolidationRequests(t, fx.dbPath))
	}
}

func TestCodexPromptOnlyRefinementCoverageAndCadence(t *testing.T) {
	fx := newConsolidationHookFixture(t, "sess-codex-prompt-coverage")
	writeConsolidationConfig(t, os.Getenv("HOME"), `{"min_commands":20,"stop_cadence":8,"codex_prompt_only":true}`)
	if code, _ := fx.runTranscriptClient(t, "codex", "first"); code != 0 {
		t.Fatalf("first Stop=%d", code)
	}
	// Keep two pending handoffs to prove accepted coverage supersedes the older one.
	seedTranscriptsAfterNow(t, fx.dbPath, fx.eventDS, fx.sessionID, "evt-before-coverage", 8)
	if code, _ := fx.runTranscriptClient(t, "codex", "second"); code != 0 {
		t.Fatalf("second Stop=%d", code)
	}
	if got := countConsolidationRequests(t, fx.dbPath); got != 2 {
		t.Fatalf("pending rows=%d, want 2", got)
	}

	// Persist an actual refinement through the CLI path, rather than stamping the
	// ledger directly. It covers the newest request and supersedes the older one.
	refineSession(t, fx, fx.sessionID, queryLatestEventID(t, fx.dbPath, fx.sessionID))
	newPrompt := func(out io.Writer) *cobra.Command {
		root := cli.NewRootCLI(cli.WithStoreManagement(fx.storeUC), cli.WithEvent(fx.eventUC), cli.WithConsolidationRequest(fx.requestUC), cli.WithDatabasePathSetter(fx.db.SetPath)).Command()
		root.SetOut(out)
		root.SetErr(&bytes.Buffer{})
		root.SetIn(strings.NewReader(`{"session_id":"` + fx.sessionID + `","cwd":"/tmp","prompt":"next"}`))
		root.SetArgs([]string{"hook", "prompt", "codex", "--db-path", fx.dbPath})
		return root
	}
	var out bytes.Buffer
	if err := newPrompt(&out).Execute(); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("accepted coverage redelivered a stale request: %q", out.String())
	}

	// New command work and a full cadence window after coverage create exactly
	// one new handoff, which is delivered once at the next prompt.
	seedCommandsAfterNow(t, fx.dbPath, fx.eventDS, fx.sessionID, "evt-after-coverage-command", 20)
	seedTranscriptsAfterNow(t, fx.dbPath, fx.eventDS, fx.sessionID, "evt-after-coverage-cadence", 8)
	if code, _ := fx.runTranscriptClient(t, "codex", "post-coverage work"); code != 0 {
		t.Fatalf("post-coverage Stop=%d", code)
	}
	if got := countConsolidationRequests(t, fx.dbPath); got != 3 {
		t.Fatalf("post-coverage rows=%d, want 3", got)
	}
	out.Reset()
	if err := newPrompt(&out).Execute(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "traceary session refine"); got != 1 {
		t.Fatalf("fresh prompt deliveries=%d, want 1; output=%q", got, out.String())
	}
	out.Reset()
	if err := newPrompt(&out).Execute(); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("fresh request redelivered: %q", out.String())
	}
}

type consolidationFailingWriter struct{}

func (consolidationFailingWriter) Write([]byte) (int, error) { return 0, errors.New("writer failed") }

func TestCodexPromptOnlyRetriesAfterOutputFailure(t *testing.T) {
	fx := newConsolidationHookFixture(t, "sess-codex-prompt-retry")
	writeConsolidationConfig(t, os.Getenv("HOME"), `{"min_commands":20,"stop_cadence":8,"codex_prompt_only":true}`)
	if code, _ := fx.runTranscriptClient(t, "codex", "terminal"); code != 0 {
		t.Fatalf("Stop exit = %d, want 0", code)
	}
	newPrompt := func(out io.Writer) *cobra.Command {
		root := cli.NewRootCLI(cli.WithStoreManagement(fx.storeUC), cli.WithEvent(fx.eventUC), cli.WithConsolidationRequest(fx.requestUC), cli.WithDatabasePathSetter(fx.db.SetPath)).Command()
		root.SetOut(out)
		root.SetErr(&bytes.Buffer{})
		root.SetIn(strings.NewReader(`{"session_id":"` + fx.sessionID + `","cwd":"/tmp","prompt":"next"}`))
		root.SetArgs([]string{"hook", "prompt", "codex", "--db-path", fx.dbPath})
		return root
	}
	if err := newPrompt(consolidationFailingWriter{}).Execute(); err != nil {
		t.Fatalf("failed output must remain non-blocking: %v", err)
	}
	var out bytes.Buffer
	if err := newPrompt(&out).Execute(); err != nil {
		t.Fatalf("retry prompt error = %v", err)
	}
	if !strings.Contains(out.String(), "traceary session refine") {
		t.Fatalf("retry output = %q", out.String())
	}
}

func TestConsolidationRequest_DeliveryPerChannel(t *testing.T) {
	tests := []struct {
		name     string
		session  string
		run      func(t *testing.T, sessionID string) string
		wantPair string
	}{
		{
			name:    "hook transcript codex",
			session: "sess-deliv-transcript",
			run: func(t *testing.T, sessionID string) string {
				fx := newConsolidationHookFixture(t, sessionID)
				if code, _ := fx.runTranscriptClient(t, "codex", "one"); code != 2 {
					t.Fatalf("exit = %d, want 2", code)
				}
				return fx.dbPath
			},
			wantPair: "codex/stop_exit_2",
		},
		{
			name:    "hook prompt codex",
			session: "sess-deliv-prompt-codex",
			run: func(t *testing.T, sessionID string) string {
				fx := newEnvelopeFixture(t, sessionID, "codex", 20)
				stdout, code := fx.runPrompt(t, "codex", `{"session_id":"`+sessionID+`","cwd":"/tmp","prompt":"next"}`)
				if code != 0 || stdout == "" {
					t.Fatalf("exit = %d stdout=%q", code, stdout)
				}
				return fx.dbPath
			},
			wantPair: "codex/additional_context",
		},
		{
			name:    "hook prompt gemini",
			session: "sess-deliv-prompt-gemini",
			run: func(t *testing.T, sessionID string) string {
				fx := newEnvelopeFixture(t, sessionID, "gemini", 20)
				stdout, code := fx.runPrompt(t, "gemini", `{"session_id":"`+sessionID+`","cwd":"/tmp","prompt":"next"}`)
				if code != 0 || stdout == "" {
					t.Fatalf("exit = %d stdout=%q", code, stdout)
				}
				return fx.dbPath
			},
			wantPair: "gemini/additional_context",
		},
		{
			name:    "hook antigravity stop",
			session: "sess-deliv-agy",
			run: func(t *testing.T, sessionID string) string {
				fx := newEnvelopeFixture(t, sessionID, "antigravity", 20)
				stdout, code := fx.runAntigravityStop(t, antigravityStopPayload(t, sessionID, true, false))
				if code != 0 || !strings.Contains(stdout, `"decision":"continue"`) {
					t.Fatalf("exit = %d stdout=%q", code, stdout)
				}
				return fx.dbPath
			},
			wantPair: "antigravity/additional_context",
		},
		{
			name:    "hook grok stop",
			session: "019f0000-0000-7000-8000-000000000277",
			run: func(t *testing.T, sessionID string) string {
				fx := newEnvelopeFixture(t, sessionID, "grok", 20)
				stdout, code := fx.runGrokStop(t, grokStopPayload(t, sessionID, true, false))
				if code != 0 || !strings.Contains(stdout, `"decision":"block"`) {
					t.Fatalf("exit = %d stdout=%q", code, stdout)
				}
				return fx.dbPath
			},
			wantPair: "grok/additional_context",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbPath := tt.run(t, tt.session)
			row := mustConsolidationRow(t, dbPath, tt.session)
			got := row.sessionID // client is not on consolidationRow
			_ = got
			pair := queryConsolidationClientDelivery(t, dbPath, tt.session)
			if pair != tt.wantPair {
				t.Fatalf("client/delivery = %q, want %q", pair, tt.wantPair)
			}
			if _, err := types.ConsolidationDeliveryFrom(row.delivery); err != nil {
				t.Fatalf("ConsolidationDeliveryFrom(%q) = %v", row.delivery, err)
			}
		})
	}
}

func queryConsolidationClientDelivery(t *testing.T, dbPath, sessionID string) string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()
	var client, delivery string
	if err := db.QueryRow(`SELECT client, delivery FROM consolidation_requests WHERE session_id = ?`, sessionID).Scan(&client, &delivery); err != nil {
		t.Fatalf("client/delivery: %v", err)
	}
	return client + "/" + delivery
}

type consolidationHookFixture struct {
	sessionID   string
	dbPath      string
	db          *sqliteinfra.Database
	eventDS     *sqliteinfra.EventDatasource
	sessionDS   *sqliteinfra.SessionDatasource
	storeUC     usecase.StoreManagementUsecase
	eventUC     usecase.EventUsecase
	pressureUC  usecase.ConsolidationPressureUsecase
	requestUC   usecase.ConsolidationRequestUsecase
	refineUC    usecase.SessionRefinementUsecase
	request     *consolidationRequestUsecaseStub
	order       model.SessionEventOrderRepository
	omitRequest bool
}

func newConsolidationHookFixture(t *testing.T, sessionID string) *consolidationHookFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TRACEARY_HOOK_STATE_DIR", t.TempDir())
	t.Setenv("TRACEARY_WORKSPACE", "github.com/dogfood/test")

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "traceary.db")
	db := sqliteinfra.NewDatabase(dbPath, os.DirFS(filepath.Join("..", "..", "schema", "sqlite", "migrations")))
	eventDS := sqliteinfra.NewEventDatasource(db)
	sessionDS := sqliteinfra.NewSessionDatasource(db)
	refinementDS := sqliteinfra.NewSessionRefinementDatasource(db)
	ledger := sqliteinfra.NewConsolidationRequestDatasource(db)
	storeUC := usecase.NewStoreManagementUsecase(sqliteinfra.NewStoreManagementDatasource(db))
	if err := storeUC.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	base := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	session := model.NewSession(types.SessionID(sessionID), base, "cli", "claude", "ws")
	start, err := model.NewEventWithClock(
		"evt-start", types.EventKindSessionStarted, "cli", "claude",
		types.SessionID(sessionID), "ws", "start",
		fixedClock{at: base},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessionDS.SaveBoundary(ctx, session, start); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		cmd, err := model.NewEventWithClock(
			types.EventID("evt-cmd-"+strconv.Itoa(i)), types.EventKindCommandExecuted, "cli", "claude",
			types.SessionID(sessionID), "ws", "cmd",
			fixedClock{at: base.Add(time.Duration(i+2) * time.Second)},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := eventDS.Save(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}

	return &consolidationHookFixture{
		sessionID:  sessionID,
		dbPath:     dbPath,
		db:         db,
		eventDS:    eventDS,
		sessionDS:  sessionDS,
		storeUC:    storeUC,
		eventUC:    usecase.NewEventUsecase(eventDS, eventDS),
		pressureUC: usecase.NewConsolidationPressureUsecase(eventDS, refinementDS, sessionDS, ledger),
		requestUC:  usecase.NewConsolidationRequestUsecase(ledger, types.SystemClock{}),
		refineUC:   usecase.NewSessionRefinementUsecase(sessionDS, refinementDS, eventDS, types.SystemClock{}),
		order:      eventDS,
	}
}

func (fx *consolidationHookFixture) runTranscript(t *testing.T, turn string) (int, string) {
	t.Helper()
	return fx.runTranscriptClient(t, "claude", turn)
}

func (fx *consolidationHookFixture) runTranscriptClient(t *testing.T, client, turn string) (int, string) {
	t.Helper()
	payload := `{"session_id":"` + fx.sessionID + `","cwd":"/tmp","last_assistant_message":"` + turn + `","prompt_response":"` + turn + `"}`
	opts := []cli.RootCLIOption{
		cli.WithStoreManagement(fx.storeUC),
		cli.WithEvent(fx.eventUC),
		cli.WithConsolidationPressure(fx.pressureUC),
		cli.WithSessionEventOrder(fx.order),
		cli.WithDatabasePathSetter(fx.db.SetPath),
	}
	if fx.request != nil {
		opts = append(opts, cli.WithConsolidationRequest(fx.request))
	} else if !fx.omitRequest {
		opts = append(opts, cli.WithConsolidationRequest(fx.requestUC))
	}
	rootCmd := cli.NewRootCLI(opts...).Command()
	rootCmd.SetIn(strings.NewReader(payload))
	rootCmd.SetOut(&bytes.Buffer{})
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{"hook", "transcript", client, "--db-path", fx.dbPath})
	err := rootCmd.Execute()
	if err == nil {
		return 0, ""
	}
	var coder interface{ ExitCode() int }
	if errors.As(err, &coder) {
		return coder.ExitCode(), err.Error()
	}
	t.Fatalf("Execute() error = %v (type %T)", err, err)
	return 0, ""
}

func refineSession(t *testing.T, fx *consolidationHookFixture, sessionID, coversTo string) {
	t.Helper()
	rootCmd := cli.NewRootCLI(
		cli.WithStoreManagement(fx.storeUC),
		cli.WithSessionRefinement(fx.refineUC),
		cli.WithConsolidationRequest(fx.requestUC),
		cli.WithDatabasePathSetter(fx.db.SetPath),
	).Command()
	rootCmd.SetOut(&bytes.Buffer{})
	rootCmd.SetErr(&bytes.Buffer{})
	rootCmd.SetArgs([]string{
		"session", "refine", sessionID,
		"--summary", "folded",
		"--covers-to", coversTo,
		"--produced-by", "agent",
		"--db-path", fx.dbPath,
	})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("session refine error = %v", err)
	}
}

type consolidationRow struct {
	sessionID string
	signal    string
	pressure  int64
	threshold int64
	reRequest int
	delivery  string
	atEventID string
	outcome   sql.NullString
	reason    string
}

func mustConsolidationRow(t *testing.T, dbPath, sessionID string) consolidationRow {
	t.Helper()
	rows := listConsolidationRequests(t, dbPath)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].sessionID != sessionID {
		t.Fatalf("session_id = %s, want %s", rows[0].sessionID, sessionID)
	}
	return rows[0]
}

func listConsolidationRequests(t *testing.T, dbPath string) []consolidationRow {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()
	result, err := db.Query(`SELECT session_id, signal, pressure_value, threshold_value, re_request, delivery, at_event_id, refine_outcome, refine_reason FROM consolidation_requests ORDER BY id`)
	if err != nil {
		t.Fatalf("query consolidation_requests: %v", err)
	}
	defer func() { _ = result.Close() }()
	var rows []consolidationRow
	for result.Next() {
		var row consolidationRow
		if err := result.Scan(&row.sessionID, &row.signal, &row.pressure, &row.threshold, &row.reRequest, &row.delivery, &row.atEventID, &row.outcome, &row.reason); err != nil {
			t.Fatalf("scan: %v", err)
		}
		rows = append(rows, row)
	}
	if err := result.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return rows
}

func countConsolidationRequests(t *testing.T, dbPath string) int {
	t.Helper()
	return len(listConsolidationRequests(t, dbPath))
}

func seedTranscriptsAfterNow(t *testing.T, dbPath string, eventDS *sqliteinfra.EventDatasource, sessionID, prefix string, n int) {
	t.Helper()
	ctx := context.Background()
	base := time.Now().UTC().Add(time.Second)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var latest string
	if err := db.QueryRow(`SELECT COALESCE(MAX(created_at_norm), '') FROM events WHERE session_id = ?`, sessionID).Scan(&latest); err != nil {
		t.Fatal(err)
	}
	if latest != "" {
		at, err := time.Parse(time.RFC3339Nano, latest)
		if err != nil {
			t.Fatal(err)
		}
		if at.After(base) {
			base = at.Add(time.Second)
		}
	}
	for i := 0; i < n; i++ {
		event, err := model.NewEventWithClock(
			types.EventID(prefix+"-"+strconv.Itoa(i)), types.EventKindTranscript, "cli", "claude",
			types.SessionID(sessionID), "ws", "gap",
			fixedClock{at: base.Add(time.Duration(i) * time.Second)},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := eventDS.Save(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
}

func seedCommandsAfterNow(t *testing.T, dbPath string, eventDS *sqliteinfra.EventDatasource, sessionID, prefix string, n int) {
	t.Helper()
	base := latestEventTime(t, dbPath, sessionID).Add(time.Second)
	for i := 0; i < n; i++ {
		event, err := model.NewEventWithClock(
			types.EventID(prefix+"-"+strconv.Itoa(i)), types.EventKindCommandExecuted, "cli", "codex",
			types.SessionID(sessionID), "ws", "command",
			fixedClock{at: base.Add(time.Duration(i) * time.Second)},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := eventDS.Save(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
}

func latestEventTime(t *testing.T, dbPath, sessionID string) time.Time {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var latest string
	if err := db.QueryRow(`SELECT MAX(created_at_norm) FROM events WHERE session_id = ?`, sessionID).Scan(&latest); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339Nano, latest)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func queryLatestEventID(t *testing.T, dbPath, sessionID string) string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()
	var id string
	if err := db.QueryRow(`SELECT id FROM events WHERE session_id = ? ORDER BY created_at_norm DESC, id DESC LIMIT 1`, sessionID).Scan(&id); err != nil {
		t.Fatalf("latest event: %v", err)
	}
	return id
}
