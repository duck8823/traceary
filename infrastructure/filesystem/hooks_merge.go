package filesystem

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/model"
)

// hookMergeDiff describes how a non-destructive merge would change the
// Traceary-managed subset of a hook configuration. The four event slices
// are disjoint and sorted alphabetically for stable output.
//
// AddedEvents     : the event had no Traceary-managed commands in the
//
//	existing config but the desired config includes at
//	least one Traceary command for it.
//
// RefreshedEvents : the event already had Traceary-managed commands in
//
//	the existing config, but the normalized command set
//	is different from the desired set (upgrade, demotion,
//	or binary-path rename).
//
// PreservedEvents : the normalized Traceary command set is identical, so
//
//	re-running would produce the same bytes.
//
// RemovedEvents   : the event is only in the existing config (no longer
//
//	emitted by the current release) but held Traceary-
//	managed commands; the merge strips those so the
//	Traceary footprint on disk stays consistent with the
//	running binary.
type hookMergeDiff struct {
	AddedEvents     []string
	RefreshedEvents []string
	PreservedEvents []string
	RemovedEvents   []string
}

// mergeHooksDocument is the original merge entry point that discards the
// diff. Kept for callers that only need the merged bytes.
func mergeHooksDocument(existingContent []byte, hooks model.Hooks) ([]byte, error) {
	merged, _, err := mergeHooksDocumentWithDiff(existingContent, hooks)
	return merged, err
}

// mergeHooksDocumentWithDiff merges the desired Hooks aggregate with the
// existing JSON settings bytes (same semantics as mergeHooksDocument) and
// additionally returns a per-event diff so callers can report what changed.
func mergeHooksDocumentWithDiff(existingContent []byte, hooks model.Hooks) ([]byte, hookMergeDiff, error) {
	var diff hookMergeDiff

	desired := hooksDocumentOf(hooks)

	if len(strings.TrimSpace(string(existingContent))) == 0 {
		for _, event := range hooks.EventOrder() {
			if hasTracearyManagedCommands(desired.Hooks[event]) {
				diff.AddedEvents = append(diff.AddedEvents, event)
			}
		}
		sort.Strings(diff.AddedEvents)
		encoded, err := marshalHooks(hooks)
		return encoded, diff, err
	}

	root := map[string]json.RawMessage{}
	if err := json.Unmarshal(existingContent, &root); err != nil {
		return nil, diff, xerrors.Errorf("existing settings file must contain a JSON object: %w", err)
	}

	existingHooks := map[string][]hookMatcherDocument{}
	if hooksValue, ok := root["hooks"]; ok && len(strings.TrimSpace(string(hooksValue))) > 0 {
		if err := json.Unmarshal(hooksValue, &existingHooks); err != nil {
			return nil, diff, xerrors.Errorf("existing hooks field must be a JSON object whose values are hook arrays: %w", err)
		}
	}

	desiredEventSet := make(map[string]struct{}, len(hooks.EventOrder()))
	for _, event := range hooks.EventOrder() {
		desiredEventSet[event] = struct{}{}
		desiredKeys := tracearyManagedKeySet(desired.Hooks[event])
		if len(desiredKeys) == 0 {
			continue
		}
		existingKeys := tracearyManagedKeySet(existingHooks[event])
		switch {
		case len(existingKeys) == 0:
			diff.AddedEvents = append(diff.AddedEvents, event)
		case managedKeySetsEqual(existingKeys, desiredKeys):
			diff.PreservedEvents = append(diff.PreservedEvents, event)
		default:
			diff.RefreshedEvents = append(diff.RefreshedEvents, event)
		}
	}
	// Obsolete events: existing Traceary-managed entries for events the
	// current release no longer emits. We strip those commands during
	// the merge (empty desired matcher list) so upgrades remove hooks
	// that were retired between releases, and surface them under
	// RemovedEvents so the CLI summary can explain the change.
	for event, matchers := range existingHooks {
		if _, inDesired := desiredEventSet[event]; inDesired {
			continue
		}
		if len(tracearyManagedKeySet(matchers)) == 0 {
			continue
		}
		diff.RemovedEvents = append(diff.RemovedEvents, event)
	}
	sort.Strings(diff.AddedEvents)
	sort.Strings(diff.RefreshedEvents)
	sort.Strings(diff.PreservedEvents)
	sort.Strings(diff.RemovedEvents)

	for event, desiredMatchers := range desired.Hooks {
		existingHooks[event] = mergeHookMatchers(existingHooks[event], desiredMatchers)
	}
	for _, event := range diff.RemovedEvents {
		// Strip Traceary-managed commands for retired events; leave the
		// event entry behind (empty) if non-Traceary hooks remain, or
		// drop the key entirely otherwise so the file stays clean.
		filtered := mergeHookMatchers(existingHooks[event], nil)
		if len(filtered) == 0 {
			delete(existingHooks, event)
		} else {
			existingHooks[event] = filtered
		}
	}

	encodedHooks, err := json.MarshalIndent(existingHooks, "", "  ")
	if err != nil {
		return nil, diff, xerrors.Errorf("failed to marshal merged hooks JSON: %w", err)
	}
	root["hooks"] = encodedHooks

	encodedRoot, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, diff, xerrors.Errorf("failed to marshal merged settings JSON: %w", err)
	}

	return encodedRoot, diff, nil
}

func removeTracearyManagedHooks(existingContent []byte) ([]byte, []application.HookManagedEntry, error) {
	root := map[string]json.RawMessage{}
	if err := json.Unmarshal(existingContent, &root); err != nil {
		return nil, nil, xerrors.Errorf("existing settings file must contain a JSON object: %w", err)
	}

	hooksValue, ok := root["hooks"]
	if !ok {
		return existingContent, nil, nil
	}
	hooks := map[string][]json.RawMessage{}
	if err := json.Unmarshal(hooksValue, &hooks); err != nil {
		return nil, nil, xerrors.Errorf("existing hooks field must be a JSON object whose values are hook arrays: %w", err)
	}

	removed := make([]application.HookManagedEntry, 0)
	for event, matchers := range hooks {
		keptMatchers := make([]json.RawMessage, 0, len(matchers))
		for _, matcherRaw := range matchers {
			matcher := map[string]json.RawMessage{}
			if err := json.Unmarshal(matcherRaw, &matcher); err != nil {
				return nil, nil, xerrors.Errorf("hook matcher for event %s must be a JSON object: %w", event, err)
			}
			matcherValue := ""
			if rawMatcher, ok := matcher["matcher"]; ok {
				if err := json.Unmarshal(rawMatcher, &matcherValue); err != nil {
					return nil, nil, xerrors.Errorf("hook matcher value for event %s must be a string: %w", event, err)
				}
			}
			commandsRaw, ok := matcher["hooks"]
			if !ok {
				return nil, nil, xerrors.Errorf("hook matcher for event %s must contain a hooks array", event)
			}
			commands := []json.RawMessage{}
			if err := json.Unmarshal(commandsRaw, &commands); err != nil {
				return nil, nil, xerrors.Errorf("hook commands for event %s must be an array: %w", event, err)
			}
			keptCommands := make([]json.RawMessage, 0, len(commands))
			matcherChanged := false
			for _, commandRaw := range commands {
				var command struct {
					Name    string `json:"name"`
					Command string `json:"command"`
				}
				if err := json.Unmarshal(commandRaw, &command); err != nil {
					return nil, nil, xerrors.Errorf("hook command for event %s must be a JSON object: %w", event, err)
				}
				managedKey := extractTracearyManagedKeyFromEntry(command.Name, command.Command)
				if managedKey == "" {
					keptCommands = append(keptCommands, commandRaw)
					continue
				}
				matcherChanged = true
				removed = append(removed, application.HookManagedEntry{
					Event: event, Matcher: matcherValue, Name: command.Name, ManagedKey: managedKey,
				})
			}
			if len(keptCommands) > 0 {
				if !matcherChanged {
					keptMatchers = append(keptMatchers, matcherRaw)
					continue
				}
				encodedCommands, err := json.Marshal(keptCommands)
				if err != nil {
					return nil, nil, xerrors.Errorf("failed to marshal retained hook commands: %w", err)
				}
				matcher["hooks"] = encodedCommands
				encodedMatcher, err := json.Marshal(matcher)
				if err != nil {
					return nil, nil, xerrors.Errorf("failed to marshal retained hook matcher: %w", err)
				}
				keptMatchers = append(keptMatchers, encodedMatcher)
			}
		}
		if len(keptMatchers) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = keptMatchers
		}
	}
	sort.Slice(removed, func(i, j int) bool {
		if removed[i].Event != removed[j].Event {
			return removed[i].Event < removed[j].Event
		}
		if removed[i].Matcher != removed[j].Matcher {
			return removed[i].Matcher < removed[j].Matcher
		}
		if removed[i].Name != removed[j].Name {
			return removed[i].Name < removed[j].Name
		}
		return removed[i].ManagedKey < removed[j].ManagedKey
	})

	encodedHooks, err := json.Marshal(hooks)
	if err != nil {
		return nil, nil, xerrors.Errorf("failed to marshal filtered hooks JSON: %w", err)
	}
	root["hooks"] = encodedHooks
	encodedRoot, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, nil, xerrors.Errorf("failed to marshal filtered settings JSON: %w", err)
	}
	return encodedRoot, removed, nil
}

// hasTracearyManagedCommands reports whether the matcher list contains at
// least one command recognized as Traceary-managed (direct hook binary
// invocation or legacy script form).
func hasTracearyManagedCommands(matchers []hookMatcherDocument) bool {
	for _, matcher := range matchers {
		for _, command := range matcher.Hooks {
			if extractTracearyManagedKey(command.Command) != "" {
				return true
			}
		}
	}
	return false
}

// tracearyManagedKeySet returns the set of normalized (matcher, managed key)
// pairs found in the matcher list. Keys are stable across binary path /
// script path rewrites, so identical sets imply identical Traceary
// coverage. The matcher pattern is part of the key because Claude Code
// uses the same command with different PostToolUse matchers for different
// `--matcher` presets — without the matcher column the diff would
// misreport a matcher-preset change as "unchanged" while the merged
// bytes actually differ.
func tracearyManagedKeySet(matchers []hookMatcherDocument) map[string]struct{} {
	keys := make(map[string]struct{})
	for _, matcher := range matchers {
		matcherValue := ""
		if matcher.Matcher != nil {
			matcherValue = *matcher.Matcher
		}
		for _, command := range matcher.Hooks {
			// Use the Name-aware extractor so entries installed with a
			// non-canonical `--traceary-bin` path (dev builds, custom
			// wrappers where filepath.Base(bin) != "traceary") are still
			// recognized through the `traceary-*` Name prefix. Without
			// this, `--upgrade` would misreport added / refreshed events
			// as `0 event(s) unchanged` even though the file changed.
			if key := extractTracearyManagedKeyFromEntry(command.Name, command.Command); key != "" {
				keys[matcherValue+"\x00"+key] = struct{}{}
			}
		}
	}
	return keys
}

func managedKeySetsEqual(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if _, ok := b[key]; !ok {
			return false
		}
	}
	return true
}

func mergeHookMatchers(existing []hookMatcherDocument, desired []hookMatcherDocument) []hookMatcherDocument {
	desiredDirectCommands := directManagedCommandSetOf(desired)
	merged := make([]hookMatcherDocument, 0, len(existing)+len(desired))
	for _, matcher := range existing {
		filteredCommands := make([]hookCommandDocument, 0, len(matcher.Hooks))
		for _, command := range matcher.Hooks {
			if isTracearyManagedHookCommandDocument(command, desiredDirectCommands) {
				continue
			}
			filteredCommands = append(filteredCommands, command)
		}
		if len(filteredCommands) == 0 {
			continue
		}
		matcher.Hooks = filteredCommands
		merged = append(merged, matcher)
	}

	return append(merged, desired...)
}

// isTracearyManagedHookCommandDocument returns true when a hook command
// document is known to be Traceary-managed. Detection uses a stable identifier
// formed from the hook script filename (and its action arguments for compact
// variants) so it catches every known Traceary hook entry even when the user
// changed the parent directory or TRACEARY_BIN value.
func isTracearyManagedHookCommandDocument(command hookCommandDocument, desiredDirectCommands map[directManagedCommand]struct{}) bool {
	if strings.HasPrefix(strings.TrimSpace(command.Name), "traceary-") {
		return true
	}

	if extractTracearyManagedKey(command.Command) != "" {
		return true
	}

	directCommand, ok := parseTracearyDirectManagedCommand(command.Command)
	if !ok {
		return false
	}

	_, managed := desiredDirectCommands[directCommand]
	return managed
}

var tracearyHookScriptPattern = regexp.MustCompile(`traceary-(session|audit|compact|prompt|transcript)\.sh`)

// ExtractTracearyManagedKey is the exported counterpart of
// extractTracearyManagedKey. Higher-level diagnostics (for example
// `traceary doctor`) need to tell Traceary-managed hook commands apart from
// user-managed ones without re-implementing the parser, and this wrapper
// keeps that parser as the single source of truth.
func ExtractTracearyManagedKey(commandValue string) string {
	return extractTracearyManagedKey(commandValue)
}

// ExtractTracearyManagedKeyFromEntry is the exported counterpart of
// extractTracearyManagedKeyFromEntry. See that function for the detection
// policy; diagnostics that can inspect both the entry name and the command
// (for example `traceary doctor`) should call this variant so a dev build
// installed via `--traceary-bin /tmp/traceary-qa` is still recognized as
// Traceary-managed through the `traceary-*` Name prefix.
func ExtractTracearyManagedKeyFromEntry(name, commandValue string) string {
	return extractTracearyManagedKeyFromEntry(name, commandValue)
}

// extractTracearyManagedKeyFromEntry returns the stable managed key derived
// from the direct-command form when either (a) the entry name starts with
// the `traceary-` prefix, or (b) the command's binary token basename is
// `traceary`. The Name-prefix shortcut keeps non-canonical `--traceary-bin`
// basenames (dev builds like `/tmp/traceary-qa`, custom wrappers) from
// being misclassified as user commands just because the binary filename
// differs from `traceary`. Falls back to extractTracearyManagedKey for
// legacy script-form entries that do not carry a `traceary-*` Name.
func extractTracearyManagedKeyFromEntry(name, commandValue string) string {
	if strings.HasPrefix(strings.TrimSpace(name), "traceary-") {
		directCommand, ok := parseTracearyDirectManagedCommand(strings.TrimSpace(commandValue))
		if ok {
			return directCommand.managedKey
		}
	}
	return extractTracearyManagedKey(commandValue)
}

// extractTracearyManagedKey returns the stable managed key (scriptName + args
// joined with ":") for a raw command string if and only if the command is a
// Traceary-managed hook invocation. Returns an empty string for unrelated
// commands.
func extractTracearyManagedKey(commandValue string) string {
	trimmedValue := strings.TrimSpace(commandValue)
	if trimmedValue == "" {
		return ""
	}

	if directKey := extractTracearyDirectManagedKey(trimmedValue); directKey != "" {
		return directKey
	}

	match := tracearyHookScriptPattern.FindStringIndex(trimmedValue)
	if match == nil {
		return ""
	}

	scriptName := trimmedValue[match[0]:match[1]]
	// The script name match ends inside a quoted shell token that contains
	// the script path (for example `'/scripts/traceary-session.sh'`). Find
	// the closing single-quote so subsequent arg parsing starts at the next
	// token rather than picking up the current token's terminator as an
	// empty argument.
	tail := trimmedValue[match[1]:]
	if closingIndex := strings.IndexByte(tail, '\''); closingIndex >= 0 {
		tail = tail[closingIndex+1:]
	}

	args := extractManagedKeyArgs(tail)
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, scriptName)
	parts = append(parts, args...)

	return strings.Join(parts, ":")
}

func extractTracearyDirectManagedKey(commandValue string) string {
	directCommand, ok := parseTracearyDirectManagedCommand(commandValue)
	if !ok {
		return ""
	}
	if !isTracearyBinaryToken(directCommand.binaryToken) {
		return ""
	}

	return directCommand.managedKey
}

type directManagedCommand struct {
	binaryToken string
	managedKey  string
}

func parseTracearyDirectManagedCommand(commandValue string) (directManagedCommand, bool) {
	tokens := parseShellWords(commandValue)
	if len(tokens) < 4 {
		return directManagedCommand{}, false
	}
	if tokens[1] != "hook" {
		return directManagedCommand{}, false
	}

	directCommand := directManagedCommand{binaryToken: tokens[0]}

	switch tokens[2] {
	case "session":
		if len(tokens) != 5 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-session.sh", tokens[3], tokens[4])
		return directCommand, true
	case "audit":
		if len(tokens) != 4 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-audit.sh", tokens[3])
		return directCommand, true
	case "compact":
		if len(tokens) != 5 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-compact.sh", tokens[3], tokens[4])
		return directCommand, true
	case "prompt":
		if len(tokens) != 4 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-prompt.sh", tokens[3])
		return directCommand, true
	case "transcript":
		if len(tokens) != 4 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-transcript.sh", tokens[3])
		return directCommand, true
	case "usage":
		if len(tokens) != 4 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-usage.sh", tokens[3])
		return directCommand, true
	case "subagent-stop":
		if len(tokens) != 4 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-subagent-stop.sh", tokens[3])
		return directCommand, true
	case "subagent-start":
		if len(tokens) != 4 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-subagent-start.sh", tokens[3])
		return directCommand, true
	case "passive":
		if len(tokens) != 5 {
			return directManagedCommand{}, false
		}
		directCommand.managedKey = managedKeyOf("traceary-passive.sh", tokens[3], tokens[4])
		return directCommand, true
	default:
		return directManagedCommand{}, false
	}
}

func directManagedCommandSetOf(matchers []hookMatcherDocument) map[directManagedCommand]struct{} {
	commands := map[directManagedCommand]struct{}{}
	for _, matcher := range matchers {
		for _, command := range matcher.Hooks {
			directCommand, ok := parseTracearyDirectManagedCommand(command.Command)
			if !ok {
				continue
			}
			commands[directCommand] = struct{}{}
		}
	}

	return commands
}

// extractManagedKeyArgs extracts the trailing single-quoted arguments that
// follow a Traceary hook script invocation. The stable managed key keeps the
// client positional argument (for example "claude") so legacy script-based
// commands and direct `traceary hook ...` commands normalize to the same key.
func extractManagedKeyArgs(tail string) []string {
	tokens := parseShellWords(tail)
	if len(tokens) == 0 {
		return nil
	}

	return tokens
}

func isTracearyBinaryToken(token string) bool {
	trimmedToken := strings.TrimSpace(token)
	if trimmedToken == "" {
		return false
	}

	base := filepath.Base(trimmedToken)
	return base == "traceary"
}

// parseShellWords tokenizes the limited shell command format used by Traceary
// hook configs. It supports whitespace-separated words plus single-quoted and
// double-quoted segments so values produced by shellQuoteHookValue (including
// apostrophe escapes like '"'"'"'"'"'"'"'"') can be reconstructed correctly.
func parseShellWords(remainder string) []string {
	var tokens []string
	var current strings.Builder
	inSingleQuotes := false
	inDoubleQuotes := false
	escaped := false
	tokenStarted := false

	flush := func() {
		if !tokenStarted {
			return
		}
		tokens = append(tokens, current.String())
		current.Reset()
		tokenStarted = false
	}

	for index := 0; index < len(remainder); index++ {
		character := remainder[index]

		if escaped {
			current.WriteByte(character)
			tokenStarted = true
			escaped = false
			continue
		}

		switch {
		case inSingleQuotes:
			if character == '\'' {
				inSingleQuotes = false
				continue
			}
			current.WriteByte(character)
			tokenStarted = true
		case inDoubleQuotes:
			switch character {
			case '"':
				inDoubleQuotes = false
			case '\\':
				if index+1 >= len(remainder) {
					current.WriteByte(character)
					tokenStarted = true
					continue
				}
				index++
				current.WriteByte(remainder[index])
				tokenStarted = true
			default:
				current.WriteByte(character)
				tokenStarted = true
			}
		default:
			switch character {
			case '\'':
				inSingleQuotes = true
				tokenStarted = true
			case '"':
				inDoubleQuotes = true
				tokenStarted = true
			case '\\':
				escaped = true
				tokenStarted = true
			case ' ', '\t', '\n', '\r':
				flush()
			default:
				current.WriteByte(character)
				tokenStarted = true
			}
		}
	}

	if escaped {
		current.WriteByte('\\')
		tokenStarted = true
	}
	flush()

	return tokens
}
