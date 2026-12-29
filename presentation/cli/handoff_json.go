package cli

import (
	"io"
	"time"

	apptypes "github.com/duck8823/traceary/application/types"
	"github.com/duck8823/traceary/domain/types"
)

type handoffOutput struct {
	Session        *handoffSessionOutput    `json:"session"`
	OtherSessions  []handoffCandidateOutput `json:"other_sessions"`
	OmittedEntries int                      `json:"omitted_entries"`
	HostMemory     hostMemoryOutput         `json:"host_memory"`
}

type handoffSessionOutput struct {
	SessionID          string                 `json:"session_id"`
	Workspace          string                 `json:"workspace"`
	RequestedWorkspace string                 `json:"requested_workspace"`
	WorkspaceFallback  bool                   `json:"workspace_fallback"`
	Label              string                 `json:"label"`
	TotalEvents        int                    `json:"total_events"`
	CommandCount       int                    `json:"command_count"`
	Agents             []string               `json:"agents"`
	SessionSummary     string                 `json:"session_summary"`
	CompactSummary     string                 `json:"compact_summary"`
	RecentCommands     []handoffCommandOutput `json:"recent_commands"`
	AcceptedMemories   int                    `json:"accepted_memory_count"`
	CandidateMemories  int                    `json:"candidate_memory_count"`
	Memories           []handoffMemoryOutput  `json:"memories"`
	MemoryNeedsReview  []handoffMemoryOutput  `json:"memory_needs_review"`
}

type handoffCommandOutput struct {
	EventID   string `json:"event_id"`
	CreatedAt string `json:"created_at"`
	Summary   string `json:"summary"`
	Truncated bool   `json:"truncated"`
}

type handoffMemoryOutput struct {
	MemoryID string `json:"memory_id"`
	Type     string `json:"type"`
	Scope    string `json:"scope"`
	Status   string `json:"status"`
	Fact     string `json:"fact"`
}

type handoffCandidateOutput struct {
	SessionID      string `json:"session_id"`
	Host           string `json:"host"`
	LastActivityAt string `json:"last_activity_at"`
	Description    string `json:"description"`
}

func writeHandoffJSON(output io.Writer, latest apptypes.LatestHandoff, hostMemory apptypes.HostMemoryPage, omitted int) error {
	out := handoffOutput{
		OtherSessions:  make([]handoffCandidateOutput, 0, len(latest.Candidates)),
		OmittedEntries: omitted,
		HostMemory:     newHostMemoryOutput(hostMemory),
	}
	if pack, ok := latest.Pack.Value(); ok {
		out.Session = newHandoffSessionOutput(pack)
	}
	for _, candidate := range latest.Candidates {
		out.OtherSessions = append(out.OtherSessions, handoffCandidateOutput{
			SessionID:      candidate.SessionID.String(),
			Host:           candidate.Agent.String(),
			LastActivityAt: candidate.LastActivityAt.UTC().Format(time.RFC3339),
			Description:    candidate.Description,
		})
	}
	return writeJSON(output, out)
}

func newHandoffSessionOutput(pack apptypes.ContextPack) *handoffSessionOutput {
	commands := make([]handoffCommandOutput, 0, len(pack.RecentCommandItems()))
	for _, item := range pack.RecentCommandItems() {
		commands = append(commands, handoffCommandOutput{
			EventID:   item.EventID().String(),
			CreatedAt: item.CreatedAt().UTC().Format(time.RFC3339),
			Summary:   item.Summary(),
			Truncated: item.ResponseTruncated(),
		})
	}
	return &handoffSessionOutput{
		SessionID:          pack.SessionID().String(),
		Workspace:          pack.Workspace().String(),
		RequestedWorkspace: pack.RequestedWorkspace().String(),
		WorkspaceFallback:  pack.WorkspaceFallbackUsed(),
		Label:              pack.Label(),
		TotalEvents:        pack.TotalEvents(),
		CommandCount:       pack.CommandCount(),
		Agents:             append([]string{}, pack.Agents()...),
		SessionSummary:     pack.WorkingState().SessionSummary(),
		CompactSummary:     pack.WorkingState().CompactSummary(),
		RecentCommands:     commands,
		AcceptedMemories:   pack.AcceptedMemoryCount(),
		CandidateMemories:  pack.CandidateMemoryCount(),
		Memories:           newHandoffMemoryOutputs(pack.Memories()),
		MemoryNeedsReview:  newHandoffMemoryOutputs(pack.MemoryNeedsReview()),
	}
}

func newHandoffMemoryOutputs(memories []apptypes.MemorySummary) []handoffMemoryOutput {
	out := make([]handoffMemoryOutput, 0, len(memories))
	for _, memory := range memories {
		out = append(out, handoffMemoryOutput{
			MemoryID: memory.MemoryID().String(),
			Type:     memory.MemoryType().String(),
			Scope:    handoffScope(memory.Scope()),
			Status:   memory.Status().String(),
			Fact:     memory.Fact(),
		})
	}
	return out
}

func handoffScope(scope types.MemoryScope) string {
	return scope.Kind().String() + ":" + scope.Key()
}
