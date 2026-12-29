package cli

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

// prepareShowRefinementRequest runs before cobra checks required flags. Showing
// a request takes none of the flags that describe a refinement to store.
func prepareShowRefinementRequest(cmd *cobra.Command) error {
	var rejected []string
	for _, name := range []string{"summary", "covers-to", "keywords", "produced-by", "ask"} {
		if cmd.Flags().Changed(name) {
			rejected = append(rejected, "--"+name)
		}
	}
	if len(rejected) > 0 {
		return xerrors.Errorf(Localize("--show-request stores nothing and cannot be combined with %s", "--show-request は何も保存しないため %s と併用できません"), strings.Join(rejected, ", "))
	}
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		delete(flag.Annotations, cobra.BashCompOneRequiredFlag)
	})
	return nil
}

// showRefinementRequestJSON is the --json contract of `session refine --show-request`.
type showRefinementRequestJSON struct {
	SessionID string                        `json:"session_id"`
	Request   *outstandingRefinementRequest `json:"request"`
}

type outstandingRefinementRequest struct {
	Client          string `json:"client"`
	RequestedAt     string `json:"requested_at"`
	CoversToEventID string `json:"covers_to_event_id"`
	Commands        int64  `json:"commands"`
}

// runShowRefinementRequest deliberately skips store initialization: that takes
// the store lease, which a host sandbox does not allow.
func (c *RootCLI) runShowRefinementRequest(ctx context.Context, output io.Writer, dbPath, rawSessionID string, asJSON bool) error {
	if c.outstandingRequestInspector == nil {
		return xerrors.New(Localize("refinement request reader is not configured", "refinement 依頼の読み取りが設定されていません"))
	}
	resolvedDBPath, err := resolveDBPath(dbPath)
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to resolve DB path", "DB パスの解決に失敗しました"), err)
	}
	sessionID, err := types.SessionIDFrom(strings.TrimSpace(rawSessionID))
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("invalid session id", "session id が不正です"), err)
	}
	found, err := c.outstandingRequestInspector.FindOutstanding(ctx, resolvedDBPath, sessionID)
	if err != nil {
		return xerrors.Errorf("%s: %w", Localize("failed to read the refinement request", "refinement 依頼の読み取りに失敗しました"), err)
	}
	storeFlag := ""
	if strings.TrimSpace(dbPath) != "" {
		storeFlag = " --db-path " + shellQuote(resolvedDBPath)
	}
	return printOutstandingRefinementRequest(output, sessionID, found, storeFlag, asJSON)
}

func printOutstandingRefinementRequest(output io.Writer, sessionID types.SessionID, found types.Optional[*model.ConsolidationRequest], storeFlag string, asJSON bool) error {
	request, ok := found.Value()
	if asJSON {
		payload := showRefinementRequestJSON{SessionID: sessionID.String()}
		if ok {
			payload.Request = &outstandingRefinementRequest{
				Client:          request.Client(),
				RequestedAt:     formatJSONTime(request.RequestedAt()),
				CoversToEventID: request.AtEventID().String(),
				Commands:        request.PressureValue(),
			}
		}
		if err := json.NewEncoder(output).Encode(payload); err != nil {
			return xerrors.Errorf("failed to print the refinement request JSON: %w", err)
		}
		return nil
	}
	text := localizef("No outstanding refinement request for session %s.\n", "セッション %s に未対応の refinement 依頼はありません。\n", sessionID)
	if ok {
		text = localizef(
			"The Traceary consolidation hook recorded this refinement request in the store. It is still open.\n"+
				"session: %[1]s\ncovers-to: %[2]s\nrequested at: %[3]s by the %[4]s hook, after %[5]d audited commands\n"+
				"The summary covers the session up to the covers-to event. Later work belongs to the next refinement.\n"+
				"Run: traceary session refine %[1]s --covers-to %[2]s --summary \"<why + what changed>\" --produced-by agent%[6]s\n",
			"Traceary の consolidation hook がこの refinement 依頼をストアに記録しました。まだ未対応です。\n"+
				"session: %[1]s\ncovers-to: %[2]s\n依頼日時: %[3]s（%[4]s の hook、監査コマンド %[5]d 件の時点）\n"+
				"要約の対象は covers-to のイベントまでです。それ以降の作業は次の refinement に含めます。\n"+
				"実行: traceary session refine %[1]s --covers-to %[2]s --summary \"<理由 + 変更内容>\" --produced-by agent%[6]s\n",
			sessionID, request.AtEventID(), formatJSONTime(request.RequestedAt()), request.Client(), request.PressureValue(), storeFlag,
		)
	}
	if _, err := io.WriteString(output, text); err != nil {
		return xerrors.Errorf("failed to print the refinement request: %w", err)
	}
	return nil
}
