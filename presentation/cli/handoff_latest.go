package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
)

const (
	// latestHandoffMaxBytes bounds the output when no session was named. The
	// shell audit of the calling host stores that output in full.
	latestHandoffMaxBytes = 16 * 1024
	// latestHandoffSummaryBytes bounds the session summary inside it. The full
	// text stays available through --session-id.
	latestHandoffSummaryBytes = 8 * 1024
	latestHandoffMinSummary   = 256
	latestHandoffLabelRunes   = 200
)

// callingSessionEnv lists the variables hosts set for the shell commands they
// run, holding the ID their hooks record as the session ID.
var callingSessionEnv = []string{"CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID"}

// callingSessions returns the sessions this command may have been run from.
// Both variables are set when one host was started from the other.
func callingSessions() []types.SessionID {
	var ids []types.SessionID
	for _, name := range callingSessionEnv {
		if id := strings.TrimSpace(os.Getenv(name)); id != "" {
			ids = append(ids, types.SessionID(id))
		}
	}
	return ids
}

// writeLatestHandoff prints the latest work session and the other recent ones
// within latestHandoffMaxBytes.
func writeLatestHandoff(output io.Writer, latest apptypes.LatestHandoff, asJSON bool) error {
	text, err := renderLatestHandoff(latest, asJSON, latestHandoffMaxBytes)
	if err != nil {
		return err
	}
	if _, err := output.Write(text); err != nil {
		return xerrors.Errorf("failed to print handoff: %w", err)
	}
	return nil
}

func renderLatestHandoff(latest apptypes.LatestHandoff, asJSON bool, maxBytes int) ([]byte, error) {
	pack, found := latest.Pack.Value()
	if !found {
		var buf bytes.Buffer
		if asJSON {
			err := writeHandoffJSON(&buf, latest, 0)
			return buf.Bytes(), err
		}
		err := writeHandoffText(&buf, latest.Pack)
		return buf.Bytes(), err
	}

	fullSummary := pack.WorkingState().SessionSummary()
	summaryBytes := latestHandoffSummaryBytes
	pack = pack.
		WithLabel(truncateNormalized(pack.Label(), latestHandoffLabelRunes)).
		WithSessionSummary(application.WakeSummaryExcerpt(fullSummary, pack.SessionID().String(), int64(summaryBytes)))
	omitted := 0
	for {
		var buf bytes.Buffer
		latest.Pack = types.Some(pack)
		if err := writeLatestHandoffOnce(&buf, latest, asJSON, omitted); err != nil {
			return nil, err
		}
		if buf.Len() <= maxBytes {
			return buf.Bytes(), nil
		}
		if smaller, ok := pack.DropLastEntry(); ok {
			pack = smaller
			omitted++
			continue
		}
		if summaryBytes < latestHandoffMinSummary {
			return nil, xerrors.Errorf("handoff output exceeds %d bytes", maxBytes)
		}
		summaryBytes /= 2
		pack = pack.WithSessionSummary(application.WakeSummaryExcerpt(fullSummary, pack.SessionID().String(), int64(summaryBytes)))
	}
}

func writeLatestHandoffOnce(output io.Writer, latest apptypes.LatestHandoff, asJSON bool, omitted int) error {
	if asJSON {
		return writeHandoffJSON(output, latest, omitted)
	}
	if err := writeHandoffText(output, latest.Pack); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("OTHER_SESSIONS:\n")
	for _, candidate := range latest.Candidates {
		fmt.Fprintf(&b, "- session_id=%s host=%s last_activity=%s description=%q\n",
			candidate.SessionID, formatOptionalColumn(candidate.Agent.String()),
			candidate.LastActivityAt.UTC().Format(time.RFC3339), candidate.Description)
	}
	if len(latest.Candidates) == 0 {
		b.WriteString("-\n")
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "OMITTED_ENTRIES: %d\n", omitted)
	}
	if _, err := io.WriteString(output, b.String()); err != nil {
		return xerrors.Errorf("failed to print other sessions: %w", err)
	}
	return nil
}
