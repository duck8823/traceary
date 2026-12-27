package filesystem

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

type claudeUsageEnvelope struct {
	Type       string          `json:"type"`
	Timestamp  string          `json:"timestamp"`
	SessionID  string          `json:"session_id"`
	SessionID2 string          `json:"sessionId"`
	RequestID  string          `json:"requestId"`
	Message    json.RawMessage `json:"message"`
	Usage      json.RawMessage `json:"usage"`
	ModelUsage json.RawMessage `json:"modelUsage"`
	Subtype    string          `json:"subtype"`
	IsError    bool            `json:"is_error"`
}

type claudeAssistantMessage struct {
	ID    string          `json:"id"`
	Model string          `json:"model"`
	Usage json.RawMessage `json:"usage"`
}

type claudeRawUsageCounters struct {
	InputTokens         *int64 `json:"input_tokens"`
	InputTokensCamel    *int64 `json:"inputTokens"`
	CacheReadTokens     *int64 `json:"cache_read_input_tokens"`
	CacheReadCamel      *int64 `json:"cacheReadInputTokens"`
	CacheCreationTokens *int64 `json:"cache_creation_input_tokens"`
	CacheCreationCamel  *int64 `json:"cacheCreationInputTokens"`
	OutputTokens        *int64 `json:"output_tokens"`
	OutputTokensCamel   *int64 `json:"outputTokens"`
}

const claudeTranscriptStateSchema = 1

// claudeTranscriptState is what a later read needs to keep accounting mutually
// exclusive. It is persisted, so it holds counters and flags only.
type claudeTranscriptState struct {
	Schema           int  `json:"schema"`
	BoundaryObserved bool `json:"boundary_observed"`
	// CallsAreAdditive is set by the first call with counters that precedes any
	// run summary. A summary after it would count the same tokens again. Only the
	// order inside the file decides, so splitting or repeating a read cannot
	// change how a record is accounted.
	CallsAreAdditive bool                           `json:"calls_are_additive"`
	Terminal         *application.ClaudeUsageSample `json:"terminal"`
}

type claudeTranscriptParser struct {
	sessionID          string
	fallbackObservedAt time.Time
	state              claudeTranscriptState
	newTerminal        bool
	calls              []application.ClaudeUsageSample
	seenCalls          map[string]application.ClaudeUsageSample
	conflicts          int
}

func newClaudeTranscriptParser(sessionID string, fallbackObservedAt time.Time) *claudeTranscriptParser {
	return &claudeTranscriptParser{
		sessionID: sessionID, fallbackObservedAt: fallbackObservedAt,
		state:     claudeTranscriptState{Schema: claudeTranscriptStateSchema},
		seenCalls: make(map[string]application.ClaudeUsageSample),
	}
}

// restore continues a saved state. It reports false when the state was written
// by an incompatible version, in which case the source is read from the start.
func (p *claudeTranscriptParser) restore(raw string) bool {
	var state claudeTranscriptState
	if err := json.Unmarshal([]byte(raw), &state); err != nil || state.Schema != claudeTranscriptStateSchema {
		return false
	}
	p.state = state
	return true
}

func (p *claudeTranscriptParser) sampleCount() int { return len(p.calls) }

func (p *claudeTranscriptParser) consume(line []byte) error {
	var envelope claudeUsageEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		return xerrors.Errorf("invalid Claude usage JSON event")
	}
	rowSessionID := strings.TrimSpace(envelope.SessionID)
	if rowSessionID == "" {
		rowSessionID = strings.TrimSpace(envelope.SessionID2)
	}
	if rowSessionID != "" && rowSessionID != p.sessionID {
		return nil
	}
	switch envelope.Type {
	case "assistant":
		return p.consumeAssistant(envelope)
	case "result":
		return p.consumeResult(envelope)
	}
	return nil
}

func (p *claudeTranscriptParser) consumeAssistant(envelope claudeUsageEnvelope) error {
	sample, identity, relevant, err := claudeAssistantUsageSample(envelope, p.sessionID, p.fallbackObservedAt)
	if err != nil {
		return err
	}
	if !relevant {
		return nil
	}
	// Set before duplicates are dropped: a later read does not know them.
	if sample.Available && p.state.Terminal == nil {
		p.state.CallsAreAdditive = true
	}
	if existing, found := p.seenCalls[identity]; found {
		if !sameClaudeUsageSample(existing, sample) {
			// Keep first-seen; one drifting re-emit must not abort the batch.
			p.conflicts++
		}
		return nil
	}
	p.seenCalls[identity] = sample
	p.calls = append(p.calls, sample)
	p.state.BoundaryObserved = true
	return nil
}

func (p *claudeTranscriptParser) consumeResult(envelope claudeUsageEnvelope) error {
	if p.state.CallsAreAdditive {
		return nil
	}
	sample, err := claudeTranscriptResultUsageSample(envelope, p.sessionID, p.fallbackObservedAt)
	if err != nil {
		return err
	}
	if p.state.Terminal != nil {
		if !sameClaudeUsageSample(*p.state.Terminal, sample) {
			return xerrors.Errorf("conflicting Claude terminal usage summaries")
		}
		return nil
	}
	p.state.Terminal = &sample
	p.newTerminal = true
	p.state.BoundaryObserved = true
	return nil
}

func (p *claudeTranscriptParser) result() application.ClaudeUsageLoadResult {
	result := application.ClaudeUsageLoadResult{
		Mode:                  application.ClaudeUsageModeTranscriptCalls,
		BoundaryObserved:      p.state.BoundaryObserved,
		ConflictingDuplicates: p.conflicts,
	}
	if p.state.Terminal != nil {
		result.Mode = application.ClaudeUsageModeOneShotStream
	}
	if p.newTerminal {
		result.Samples = append(result.Samples, *p.state.Terminal)
	}
	result.Samples = append(result.Samples, p.calls...)
	return result
}

func claudeAssistantUsageSample(
	envelope claudeUsageEnvelope,
	sessionID string,
	fallbackObservedAt time.Time,
) (application.ClaudeUsageSample, string, bool, error) {
	if len(envelope.Message) == 0 || string(envelope.Message) == "null" {
		return application.ClaudeUsageSample{}, "", false, nil
	}
	var message claudeAssistantMessage
	if err := json.Unmarshal(envelope.Message, &message); err != nil {
		return application.ClaudeUsageSample{}, "", false, xerrors.Errorf("invalid Claude assistant metadata")
	}
	requestID := strings.TrimSpace(envelope.RequestID)
	messageID := strings.TrimSpace(message.ID)
	if requestID == "" || messageID == "" || strings.ContainsAny(requestID+messageID, "\r\n\x00") {
		return application.ClaudeUsageSample{}, "", false, nil
	}
	identity := requestID + "\x00" + messageID
	counters, available, err := decodeClaudeUsage(message.Usage)
	if err != nil {
		return application.ClaudeUsageSample{}, "", false, err
	}
	if available {
		fallbackObservedAt = time.Time{}
	}
	observedAt, err := claudeObservedAt(envelope.Timestamp, available, fallbackObservedAt)
	if err != nil {
		return application.ClaudeUsageSample{}, "", false, err
	}
	return application.ClaudeUsageSample{
		RecordID:      "transcript_calls:" + opaqueClaudeIdentity(sessionID, identity),
		SourceName:    "transcript_calls",
		SourceVersion: "schema-v1",
		Model:         strings.TrimSpace(message.Model),
		Scope:         types.UsageScopeCall,
		ObservedAt:    observedAt,
		TerminalCode:  types.UsageTerminalSuccess,
		Available:     available,
		Counters:      counters,
	}, identity, true, nil
}

func claudeResultUsageSampleAt(
	envelope claudeUsageEnvelope,
	sessionID string,
	fallbackObservedAt time.Time,
) (application.ClaudeUsageSample, error) {
	return claudeResultUsageSampleWithFallback(envelope, sessionID, fallbackObservedAt, true)
}

func claudeTranscriptResultUsageSample(
	envelope claudeUsageEnvelope,
	sessionID string,
	fallbackObservedAt time.Time,
) (application.ClaudeUsageSample, error) {
	return claudeResultUsageSampleWithFallback(envelope, sessionID, fallbackObservedAt, false)
}

func claudeResultUsageSampleWithFallback(
	envelope claudeUsageEnvelope,
	sessionID string,
	fallbackObservedAt time.Time,
	allowAvailableFallback bool,
) (application.ClaudeUsageSample, error) {
	counters, available, err := decodeClaudeUsage(envelope.Usage)
	if err != nil {
		return application.ClaudeUsageSample{}, err
	}
	if available && !allowAvailableFallback {
		fallbackObservedAt = time.Time{}
	}
	observedAt, err := claudeObservedAt(envelope.Timestamp, available, fallbackObservedAt)
	if err != nil {
		return application.ClaudeUsageSample{}, err
	}
	terminal := types.UsageTerminalUnknown
	if envelope.IsError || (envelope.Subtype != "" && envelope.Subtype != "success") {
		terminal = types.UsageTerminalFailure
	} else if envelope.Subtype == "success" {
		terminal = types.UsageTerminalSuccess
	}
	return application.ClaudeUsageSample{
		RecordID:      "one_shot_stream:" + opaqueClaudeIdentity(sessionID, "terminal-result"),
		SourceName:    "one_shot_stream",
		SourceVersion: "schema-v1",
		Model:         singleClaudeModel(envelope.ModelUsage),
		Scope:         types.UsageScopeRun,
		ObservedAt:    observedAt,
		TerminalCode:  terminal,
		Available:     available,
		Counters:      counters,
	}, nil
}

func decodeClaudeUsage(raw json.RawMessage) (application.ClaudeUsageCounters, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return application.ClaudeUsageCounters{}, false, nil
	}
	var counters claudeRawUsageCounters
	if err := json.Unmarshal(raw, &counters); err != nil {
		return application.ClaudeUsageCounters{}, false, xerrors.Errorf("invalid Claude usage counters")
	}
	input := firstInt64(counters.InputTokens, counters.InputTokensCamel)
	cacheRead := firstInt64(counters.CacheReadTokens, counters.CacheReadCamel)
	cacheWrite := firstInt64(counters.CacheCreationTokens, counters.CacheCreationCamel)
	output := firstInt64(counters.OutputTokens, counters.OutputTokensCamel)
	for _, counter := range []*int64{input, cacheRead, cacheWrite, output} {
		if counter != nil && *counter < 0 {
			return application.ClaudeUsageCounters{}, false, xerrors.Errorf("invalid negative Claude usage counter")
		}
	}
	if input == nil || output == nil {
		return application.ClaudeUsageCounters{}, false, xerrors.Errorf("incomplete Claude usage counters")
	}
	return application.ClaudeUsageCounters{
		InputTokens:           input,
		CachedInputTokens:     cacheRead,
		CacheWriteInputTokens: cacheWrite,
		OutputTokens:          output,
	}, true, nil
}

func firstInt64(values ...*int64) *int64 {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func claudeObservedAt(raw string, available bool, fallback time.Time) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		if !fallback.IsZero() {
			return fallback.UTC(), nil
		}
		if available {
			return time.Time{}, xerrors.Errorf("available Claude usage requires a reportable timestamp")
		}
		return time.Unix(0, 0).UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, xerrors.Errorf("invalid Claude usage timestamp")
	}
	return parsed.UTC(), nil
}

func opaqueClaudeIdentity(sessionID, sourceIdentity string) string {
	sum := sha256.Sum256([]byte(sessionID + "\x00" + sourceIdentity))
	return hex.EncodeToString(sum[:])
}

func singleClaudeModel(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var models map[string]json.RawMessage
	if json.Unmarshal(raw, &models) != nil || len(models) != 1 {
		return ""
	}
	for model := range models {
		return strings.TrimSpace(model)
	}
	return ""
}

func sameClaudeUsageSample(left, right application.ClaudeUsageSample) bool {
	if left.RecordID != right.RecordID || left.SourceName != right.SourceName ||
		left.SourceVersion != right.SourceVersion || left.Model != right.Model ||
		left.Scope != right.Scope || !left.ObservedAt.Equal(right.ObservedAt) ||
		left.TerminalCode != right.TerminalCode || left.Available != right.Available {
		return false
	}
	leftCounters := left.Counters
	rightCounters := right.Counters
	return sameOptionalInt64(leftCounters.InputTokens, rightCounters.InputTokens) &&
		sameOptionalInt64(leftCounters.CachedInputTokens, rightCounters.CachedInputTokens) &&
		sameOptionalInt64(leftCounters.CacheWriteInputTokens, rightCounters.CacheWriteInputTokens) &&
		sameOptionalInt64(leftCounters.OutputTokens, rightCounters.OutputTokens) &&
		sameOptionalInt64(leftCounters.ReasoningOutputTokens, rightCounters.ReasoningOutputTokens) &&
		sameOptionalInt64(leftCounters.TotalTokens, rightCounters.TotalTokens)
}

func sameOptionalInt64(left, right *int64) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}
