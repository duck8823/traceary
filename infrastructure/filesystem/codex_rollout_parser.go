package filesystem

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

type codexUsageEnvelope struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexSessionMetaPayload struct {
	ID         string `json:"id"`
	CLIVersion string `json:"cli_version"`
}

type codexTurnContextPayload struct {
	TurnID string `json:"turn_id"`
	Model  string `json:"model"`
}

type codexEventDiscriminator struct {
	Type string `json:"type"`
}

type codexTerminalPayload struct {
	TurnID string `json:"turn_id"`
}

type codexTokenCountPayload struct {
	Type string `json:"type"`
	Info struct {
		TotalTokenUsage *codexRawUsageCounters `json:"total_token_usage"`
	} `json:"info"`
}

type codexRawUsageCounters struct {
	InputTokens           *int64 `json:"input_tokens"`
	CachedInputTokens     *int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens *int64 `json:"cache_write_input_tokens"`
	OutputTokens          *int64 `json:"output_tokens"`
	ReasoningOutputTokens *int64 `json:"reasoning_output_tokens"`
	TotalTokens           *int64 `json:"total_tokens"`
}

// codexRolloutSegment is one turn whose terminal boundary was not read yet.
type codexRolloutSegment struct {
	TurnID            string                 `json:"turn_id"`
	Ordinal           int                    `json:"ordinal"`
	Model             string                 `json:"model"`
	Baseline          codexRawUsageCounters  `json:"baseline"`
	BaselineValid     bool                   `json:"baseline_valid"`
	CounterRegression bool                   `json:"counter_regression"`
	Terminal          *codexRawUsageCounters `json:"terminal"`
	TerminalAt        time.Time              `json:"terminal_at"`
}

const (
	codexRolloutStateSchema = 1
	// codexTurnIDMaxBytes keeps observation identities valid and bounds what the
	// saved state can hold. Codex turn IDs are UUIDs.
	codexTurnIDMaxBytes = 128
)

// codexRolloutState is everything a later read needs to continue the cumulative
// counters. It is persisted, so it holds counters and turn identities only.
type codexRolloutState struct {
	Schema           int                    `json:"schema"`
	Version          string                 `json:"version"`
	Ordinal          int                    `json:"ordinal"`
	PreviousTerminal *codexRawUsageCounters `json:"previous_terminal"`
	LastSnapshot     *codexRawUsageCounters `json:"last_snapshot"`
	ContinuityValid  bool                   `json:"continuity_valid"`
	Active           *codexRolloutSegment   `json:"active"`
	BoundaryObserved bool                   `json:"boundary_observed"`
}

type codexRolloutParser struct {
	sessionID    string
	fallbackTime time.Time
	state        codexRolloutState
	samples      []application.CodexUsageSample
}

func newCodexRolloutParser(sessionID string, fallbackTime time.Time) *codexRolloutParser {
	return &codexRolloutParser{
		sessionID: sessionID, fallbackTime: fallbackTime,
		state: codexRolloutState{Schema: codexRolloutStateSchema, Version: "schema-v1", ContinuityValid: true},
	}
}

// restore continues a saved state. It reports false when the state was written
// by an incompatible version, in which case the source is read from the start.
func (p *codexRolloutParser) restore(raw string) bool {
	var state codexRolloutState
	if err := json.Unmarshal([]byte(raw), &state); err != nil || state.Schema != codexRolloutStateSchema {
		return false
	}
	p.state = state
	return true
}

func (p *codexRolloutParser) sampleCount() int { return len(p.samples) }

func (p *codexRolloutParser) consume(line []byte) error {
	var envelope codexUsageEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		return nil //nolint:nilerr // rollouts may hold non-JSON rows; only authoritative usage records are validated
	}
	switch envelope.Type {
	case "session_meta":
		return p.consumeSessionMeta(envelope)
	case "turn_context":
		return p.consumeTurnContext(envelope)
	case "event_msg":
		var discriminator codexEventDiscriminator
		if err := json.Unmarshal(envelope.Payload, &discriminator); err != nil {
			return xerrors.Errorf("invalid Codex event discriminator")
		}
		switch discriminator.Type {
		case "token_count":
			return p.consumeTokenCount(envelope)
		case "task_complete":
			return p.consumeTerminal(envelope, types.UsageTerminalSuccess)
		case "turn_aborted":
			return p.consumeTerminal(envelope, types.UsageTerminalAbortedStream)
		}
	}
	return nil
}

func (p *codexRolloutParser) consumeSessionMeta(envelope codexUsageEnvelope) error {
	var payload codexSessionMetaPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return xerrors.Errorf("invalid Codex session metadata")
	}
	// A declared session identity that conflicts with the requested session means
	// this rollout is not the intended evidence. Fail closed without echoing the
	// foreign identity.
	if id := strings.TrimSpace(payload.ID); id != "" && id != p.sessionID {
		return xerrors.Errorf("Codex session metadata does not match the requested session")
	}
	if version := strings.TrimSpace(payload.CLIVersion); version != "" {
		p.state.Version = version
	}
	return nil
}

func (p *codexRolloutParser) consumeTurnContext(envelope codexUsageEnvelope) error {
	var payload codexTurnContextPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil || strings.TrimSpace(payload.TurnID) == "" {
		return xerrors.Errorf("invalid Codex turn context")
	}
	turnID, model := strings.TrimSpace(payload.TurnID), strings.TrimSpace(payload.Model)
	if len(turnID) > codexTurnIDMaxBytes {
		return xerrors.Errorf("Codex turn identity exceeds %d bytes", codexTurnIDMaxBytes)
	}
	if active := p.state.Active; active != nil {
		if active.TurnID == turnID {
			// Codex repeats the same turn context when a turn resumes after
			// compaction. It is the same cumulative segment, not a retry call.
			if model != "" {
				active.Model = model
			}
			return nil
		}
		p.appendUnavailable(*active, types.UsageTerminalUnknown, p.fallbackTime)
		p.breakContinuity()
	}
	p.state.Ordinal++
	baseline, valid := zeroCodexUsageCounters(), p.state.ContinuityValid && p.state.LastSnapshot == nil
	if previous := p.state.PreviousTerminal; previous != nil {
		baseline, valid = copyCodexUsageCounters(previous), p.state.ContinuityValid && validCodexUsageCounters(previous)
	}
	p.state.Active = &codexRolloutSegment{
		TurnID: turnID, Ordinal: p.state.Ordinal, Model: model, Baseline: baseline, BaselineValid: valid,
	}
	p.state.BoundaryObserved = false
	return nil
}

func (p *codexRolloutParser) consumeTokenCount(envelope codexUsageEnvelope) error {
	var payload codexTokenCountPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil || !validCodexUsageCounters(payload.Info.TotalTokenUsage) {
		return xerrors.Errorf("invalid Codex token_count usage")
	}
	active := p.state.Active
	var observedAt time.Time
	if active != nil {
		var err error
		observedAt, err = codexUsageTimestamp(envelope.Timestamp, p.fallbackTime)
		if err != nil {
			return xerrors.Errorf("invalid Codex token_count timestamp: %w", err)
		}
	}
	snapshot := copyCodexUsageCounters(payload.Info.TotalTokenUsage)
	regressed := p.state.LastSnapshot != nil && codexUsageCountersRegress(snapshot, *p.state.LastSnapshot)
	p.state.LastSnapshot = &snapshot
	if active == nil {
		p.state.PreviousTerminal = &snapshot
		p.state.ContinuityValid = !regressed
		return nil
	}
	active.Terminal = &snapshot
	active.TerminalAt = observedAt
	active.CounterRegression = active.CounterRegression || regressed
	return nil
}

func (p *codexRolloutParser) consumeTerminal(envelope codexUsageEnvelope, code types.UsageTerminalCode) error {
	var payload codexTerminalPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil || strings.TrimSpace(payload.TurnID) == "" {
		return xerrors.Errorf("invalid Codex terminal boundary")
	}
	turnID, active := strings.TrimSpace(payload.TurnID), p.state.Active
	if len(turnID) > codexTurnIDMaxBytes {
		return xerrors.Errorf("Codex turn identity exceeds %d bytes", codexTurnIDMaxBytes)
	}
	if active == nil {
		p.state.Ordinal++
		unmatched := codexRolloutSegment{TurnID: turnID, Ordinal: p.state.Ordinal}
		p.appendUnavailable(unmatched, code, observedAtOrFallback(envelope.Timestamp, p.fallbackTime))
		p.breakContinuity()
		p.state.BoundaryObserved = true
		return nil
	}
	if active.TurnID != turnID {
		p.appendUnavailable(*active, types.UsageTerminalUnknown, observedAtOrFallback(envelope.Timestamp, p.fallbackTime))
		p.state.Active = nil
		p.breakContinuity()
		p.state.BoundaryObserved = false
		return nil
	}
	observedAt, err := codexUsageTimestamp(envelope.Timestamp, active.TerminalAt)
	if err != nil {
		return xerrors.Errorf("invalid Codex terminal timestamp: %w", err)
	}
	p.samples = append(p.samples, finalizeCodexRolloutSample(p.sessionID, p.state.Version, *active, code, observedAt))
	if active.Terminal != nil {
		snapshot := copyCodexUsageCounters(active.Terminal)
		p.state.PreviousTerminal = &snapshot
		p.state.ContinuityValid = true
	} else {
		p.breakContinuity()
	}
	p.state.Active = nil
	p.state.BoundaryObserved = true
	return nil
}

func (p *codexRolloutParser) appendUnavailable(segment codexRolloutSegment, code types.UsageTerminalCode, observedAt time.Time) {
	p.samples = append(p.samples, unavailableCodexRolloutSample(p.sessionID, p.state.Version, segment, code, observedAt))
}

func (p *codexRolloutParser) breakContinuity() {
	p.state.PreviousTerminal = nil
	p.state.ContinuityValid = false
}

func observedAtOrFallback(value string, fallback time.Time) time.Time {
	observedAt, err := codexUsageTimestamp(value, fallback)
	if err != nil {
		return fallback.UTC()
	}
	return observedAt
}

func finalizeCodexRolloutSample(
	sessionID, version string,
	segment codexRolloutSegment,
	terminalCode types.UsageTerminalCode,
	observedAt time.Time,
) application.CodexUsageSample {
	if !segment.BaselineValid || segment.CounterRegression || segment.Terminal == nil {
		return unavailableCodexRolloutSample(sessionID, version, segment, terminalCode, observedAt)
	}
	delta, ok := subtractCodexUsageCounters(*segment.Terminal, segment.Baseline)
	if !ok {
		return unavailableCodexRolloutSample(sessionID, version, segment, terminalCode, observedAt)
	}
	return application.CodexUsageSample{
		RecordID:      "rollout:" + sessionID + ":" + segment.TurnID,
		SuppressionID: "headless_stream:" + sessionID + ":" + strconv.Itoa(segment.Ordinal),
		SourceName:    "rollout_jsonl",
		SourceVersion: version,
		Model:         segment.Model,
		ObservedAt:    observedAt.UTC(),
		TerminalCode:  terminalCode,
		Available:     true,
		Counters:      applicationCodexUsageCounters(delta),
	}
}

func unavailableCodexRolloutSample(
	sessionID, version string,
	segment codexRolloutSegment,
	terminalCode types.UsageTerminalCode,
	observedAt time.Time,
) application.CodexUsageSample {
	if observedAt.IsZero() {
		observedAt = segment.TerminalAt
	}
	if observedAt.IsZero() {
		observedAt = time.Unix(0, 0).UTC()
	}
	return application.CodexUsageSample{
		RecordID:      "rollout:" + sessionID + ":" + segment.TurnID,
		SuppressionID: "headless_stream:" + sessionID + ":" + strconv.Itoa(segment.Ordinal),
		SourceName:    "rollout_jsonl",
		SourceVersion: version,
		Model:         segment.Model,
		ObservedAt:    observedAt.UTC(),
		TerminalCode:  terminalCode,
		Available:     false,
	}
}
