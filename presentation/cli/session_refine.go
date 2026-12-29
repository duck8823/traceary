package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/usecase"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

func (c *RootCLI) newSessionRefineCommand() *cobra.Command {
	var (
		dbPath      string
		showRequest bool
		summary     string
		coversTo    string
		keywords    string
		producedBy  string
		askFacts    []string
		asJSON      bool
	)

	refineCmd := &cobra.Command{
		Use:   "refine <session-id>",
		Short: Localize("Store a session refinement summary", "セッション要約（refinement）を保存する"),
		Long: Localize(
			"Store an agent-authored session refinement (L2 summary).\n\nTraceary never composes the summary text: it stores what you hand it and owns generation / coverage bookkeeping only. Replaying the same covers-to range is a no-op.\n\nWith --ask it prints the facts you may ask the user to remember and records them as \"Asked to remember:\" lines at the end of the summary, so they are not asked again. It prints none when nobody can answer.\n\nWith --show-request it only prints the request the Traceary hook left open for the session, and stores nothing. This read needs no write access to the store.\n\ncovers-from is always derived (session earliest event on first write; kept on supersede).",
			"エージェントが書いたセッション要約（L2 refinement）を保存します。\n\nTraceary は要約テキストを合成しません。渡された内容を保存し、generation / coverage の管理だけを所有します。同じ covers-to 範囲の再実行は no-op です。\n\n--ask を付けると、覚えておくかユーザーに聞いてよい事実を出力し、要約の末尾に「Asked to remember:」の行として記録します。同じことは二度聞きません。答える人がいない実行では何も出力しません。\n\n--show-request を付けると、Traceary の hook がそのセッションに出した未対応の依頼を表示するだけで、何も保存しません。ストアへの書き込み権限は要りません。\n\ncovers-from は常に導出されます（初回はセッション最古イベント、supersede 時は既存の earlier を保持）。",
		),
		Args: cobra.ExactArgs(1),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if !showRequest {
				return nil
			}
			return prepareShowRefinementRequest(cmd)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if showRequest {
				return c.runShowRefinementRequest(cmd.Context(), cmd.OutOrStdout(), dbPath, args[0], asJSON)
			}
			return c.runSessionRefine(cmd, cmd.OutOrStdout(), sessionRefineCommandInput{
				dbPath:     dbPath,
				sessionID:  strings.TrimSpace(args[0]),
				summary:    summary,
				coversTo:   strings.TrimSpace(coversTo),
				keywords:   keywords,
				producedBy: strings.TrimSpace(producedBy),
				askFacts:   askFacts,
				asJSON:     asJSON,
			})
		},
	}

	refineCmd.Flags().StringVar(&dbPath, "db-path", "", dbPathFlagUsage())
	refineCmd.Flags().StringVar(&summary, "summary", "", Localize("summary text to store (required)", "保存する要約テキスト（必須）"))
	refineCmd.Flags().StringVar(&coversTo, "covers-to", "", Localize("latest event id covered by this summary (required)", "この要約が被覆する最新イベント ID（必須）"))
	refineCmd.Flags().StringVar(&keywords, "keywords", "", Localize("comma-separated keywords", "カンマ区切りのキーワード"))
	refineCmd.Flags().StringVar(&producedBy, "produced-by", "cli", Localize("who authored the summary (default: cli)", "要約の作成者（既定: cli）"))
	refineCmd.Flags().StringArrayVar(&askFacts, "ask", nil, Localize(
		"fact to ask the user to remember (repeatable, at most 3); prints the ones to ask",
		"覚えておくかユーザーに聞きたい事実（複数指定可、最大 3 件）。聞いてよいものだけを出力する"))
	refineCmd.Flags().BoolVar(&asJSON, "json", false, Localize("print JSON output", "JSON 形式で出力する"))
	refineCmd.Flags().BoolVar(&showRequest, "show-request", false, Localize(
		"only print the refinement request the hook left open for this session (read-only)",
		"hook がこのセッションに出した未対応の refinement 依頼を表示するだけ（読み取り専用）"))
	_ = refineCmd.MarkFlagRequired("summary")
	_ = refineCmd.MarkFlagRequired("covers-to")

	return refineCmd
}

type sessionRefineCommandInput struct {
	dbPath     string
	sessionID  string
	summary    string
	coversTo   string
	keywords   string
	producedBy string
	askFacts   []string
	asJSON     bool
}

func (c *RootCLI) runSessionRefine(cmd *cobra.Command, output io.Writer, input sessionRefineCommandInput) error {
	if c.storeManagement == nil {
		return xerrors.New(Localize("initialize store usecase is not configured", "ストア初期化ユースケースが設定されていません"))
	}
	if c.sessionRefinement == nil {
		return xerrors.New(Localize("session refine usecase is not configured", "session refine ユースケースが設定されていません"))
	}

	resolvedDBPath, err := resolveDBPath(input.dbPath)
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to resolve DB path", "DB パスの解決に失敗しました"), err)
	}
	c.applyDatabasePath(resolvedDBPath)
	if err := c.storeManagement.Initialize(cmd.Context()); err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to initialize store", "ストアの初期化に失敗しました"), err)
	}

	sessionID, err := types.SessionIDFrom(input.sessionID)
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("invalid session id", "session id が不正です"), err)
	}
	producedBy := input.producedBy
	if producedBy == "" {
		producedBy = "cli"
	}
	coversTo, err := types.EventIDFrom(input.coversTo)
	if err != nil {
		c.stampConsolidationRefineOutcome(cmd.Context(), sessionID,
			types.ConsolidationRefineRejected, usecase.ConsolidationReasonInvalidCoversTo, producedBy, types.None[int]())
		return xerrors.Errorf("%s: %w", Localize("invalid covers-to event id", "covers-to イベント ID が不正です"), err)
	}

	result, err := c.sessionRefinement.Refine(cmd.Context(), usecase.SessionRefineInput{
		SessionID:         sessionID,
		Summary:           input.summary,
		Keywords:          input.keywords,
		ProducedBy:        producedBy,
		CoversTo:          coversTo,
		Degraded:          false,
		HasAgentReasoning: true,
		AskFacts:          input.askFacts,
	})
	if err != nil {
		c.stampConsolidationRefineOutcome(cmd.Context(), sessionID,
			types.ConsolidationRefineRejected, usecase.ConsolidationReasonUsecaseError, producedBy, types.None[int]())
		return xerrors.Errorf("%s: %w", Localize("failed to refine session", "session の refine に失敗しました"), err)
	}
	outcome, reason := usecase.ConsolidationRefineFromSessionOutcome(result.Outcome())
	c.stampConsolidationRefineOutcome(cmd.Context(), sessionID,
		outcome, reason, producedBy, types.Some(result.Refinement().Generation()))

	return printSessionRefineResult(output, result, input.asJSON)
}

func (c *RootCLI) stampConsolidationRefineOutcome(
	ctx context.Context,
	sessionID types.SessionID,
	outcome types.ConsolidationRefineOutcome,
	reason string,
	producedBy string,
	generation types.Optional[int],
) {
	if c.consolidationRequest == nil {
		return
	}
	if _, err := c.consolidationRequest.RecordRefineOutcome(ctx, model.ConsolidationRefineStamp{
		SessionID:  sessionID,
		Outcome:    outcome,
		Reason:     reason,
		ProducedBy: producedBy,
		Generation: generation,
	}); err != nil {
		slog.Debug("consolidation refine outcome not recorded",
			"session_id", sessionID.String(), "error", err)
	}
}

// sessionRefineJSON is the --json contract for `traceary session refine`.
type sessionRefineJSON struct {
	Outcome           string `json:"outcome"`
	SessionID         string `json:"session_id"`
	Generation        int    `json:"generation"`
	CoversFromEventID string `json:"covers_from_event_id"`
	CoversToEventID   string `json:"covers_to_event_id"`
	Summary           string `json:"summary"`
	Keywords          string `json:"keywords"`
	ProducedBy        string `json:"produced_by"`
	ProducedAt        string `json:"produced_at"`
	Degraded          bool   `json:"degraded"`
	// Ask holds the facts to ask the user about, once; absent when there are none.
	Ask []string `json:"ask,omitempty"`
}

func printSessionRefineResult(output io.Writer, result model.SessionRefineResult, asJSON bool) error {
	refinement := result.Refinement()
	if asJSON {
		payload := sessionRefineJSON{
			Outcome:           string(result.Outcome()),
			SessionID:         refinement.SessionID().String(),
			Generation:        refinement.Generation(),
			CoversFromEventID: refinement.CoversFromEventID().String(),
			CoversToEventID:   refinement.CoversToEventID().String(),
			Summary:           refinement.Summary(),
			Keywords:          refinement.Keywords(),
			ProducedBy:        refinement.ProducedBy(),
			ProducedAt:        formatJSONTime(refinement.ProducedAt()),
			Degraded:          refinement.Degraded(),
			Ask:               result.AskFacts(),
		}
		encoder := json.NewEncoder(output)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(payload); err != nil {
			return xerrors.Errorf("failed to print session refine JSON: %w", err)
		}
		return nil
	}

	var verb string
	switch result.Outcome() {
	case model.SessionRefineOutcomeCreated:
		verb = Localize("Created", "作成しました")
	case model.SessionRefineOutcomeSuperseded:
		verb = Localize("Superseded", "更新しました")
	case model.SessionRefineOutcomeUnchanged:
		verb = Localize("Unchanged", "変更なし")
	default:
		verb = string(result.Outcome())
	}
	if _, err := fmt.Fprintf(
		output,
		"%s: session=%s generation=%d covers=%s..%s\n",
		verb,
		refinement.SessionID(),
		refinement.Generation(),
		refinement.CoversFromEventID(),
		refinement.CoversToEventID(),
	); err != nil {
		return xerrors.Errorf("failed to print session refine result: %w", err)
	}
	return printAskFacts(output, result.AskFacts())
}

// printAskFacts tells the agent what to ask the user, and how to store a yes.
func printAskFacts(output io.Writer, facts []string) error {
	if len(facts) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(Localize(
		"\nAsk the user once, at the end of your reply, whether to remember:\n",
		"\n返答の最後に一度だけ、次を覚えておくかユーザーに聞いてください:\n"))
	for _, fact := range facts {
		b.WriteString("- " + fact + "\n")
	}
	b.WriteString(Localize(
		"Store a fact only after a clear yes: traceary memory store propose --user-confirmed. Do not ask again.\n",
		"明確な「はい」があったものだけを traceary memory store propose --user-confirmed で保存します。聞き直しはしません。\n"))
	if _, err := io.WriteString(output, b.String()); err != nil {
		return xerrors.Errorf("failed to print the facts to ask: %w", err)
	}
	return nil
}
