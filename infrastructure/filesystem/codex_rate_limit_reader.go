package filesystem

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"time"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
)

// Codex windows are classified by windowDurationMins, never by their
// primary/secondary position.
const (
	codexWeeklyWindowMinutes   = 7 * 24 * 60
	codexFiveHourWindowMinutes = 5 * 60
)

const (
	maxCodexAppServerLineBytes = 1 << 20
	maxCodexAppServerMessages  = 512
	codexInitializeRequestID   = "1"
	codexRateLimitsRequestID   = "2"
)

// CodexAppServerRateLimitReader spawns the host-owned `codex app-server`
// over stdio and issues account/rateLimits/read. Codex authenticates with its
// own stored login; Traceary never reads tokens, cookies, Keychain items or
// credential files, and discards the server's stderr.
type CodexAppServerRateLimitReader struct {
	command       string
	args          []string
	clientVersion string
}

// NewCodexAppServerRateLimitReader runs `codex app-server` from PATH.
func NewCodexAppServerRateLimitReader(clientVersion string) *CodexAppServerRateLimitReader {
	return NewCodexAppServerRateLimitReaderWithCommand("codex", []string{"app-server"}, clientVersion)
}

// NewCodexAppServerRateLimitReaderWithCommand runs an explicit command; tests
// use it to substitute a fake JSON-RPC server.
func NewCodexAppServerRateLimitReaderWithCommand(command string, args []string, clientVersion string) *CodexAppServerRateLimitReader {
	return &CodexAppServerRateLimitReader{command: command, args: append([]string(nil), args...), clientVersion: clientVersion}
}

func quotaReadError(code string) error { return &application.QuotaReadError{Code: code} }

// ReadWindows returns one reading per rate-limit window the app-server
// reports. Account identifiers, plan type and credits are never decoded.
func (r *CodexAppServerRateLimitReader) ReadWindows(ctx context.Context) ([]application.QuotaReading, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, application.DefaultCodexRateLimitTimeout)
		defer cancel()
	}
	// Always cancel on return so the stdout reader goroutine cannot block.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.command, r.args...) //nolint:gosec // fixed host binary or test-injected command; no user-controlled shell
	cmd.Stderr = nil
	cmd.WaitDelay = time.Second
	configureCodexAppServerProcess(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, quotaReadError(application.QuotaReadErrorSpawnFailed)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, quotaReadError(application.QuotaReadErrorSpawnFailed)
	}
	if err := cmd.Start(); err != nil {
		return nil, quotaReadError(application.QuotaReadErrorSpawnFailed)
	}
	defer stopCodexAppServer(cmd, stdin)

	messages := make(chan codexRPCMessage)
	go readCodexRPCMessages(ctx, stdout, messages)

	result, err := r.exchange(ctx, stdin, messages)
	if err != nil {
		if ctx.Err() != nil {
			return nil, quotaReadError(application.QuotaReadErrorTimeout)
		}
		return nil, err
	}
	return codexWindowReadings(result)
}

// codexAppServerShutdownGrace is how long the app-server may take to exit
// after its stdin closes before its process group is killed.
const codexAppServerShutdownGrace = 500 * time.Millisecond

// stopCodexAppServer closes stdin so the app-server can exit on its own,
// waits at most codexAppServerShutdownGrace, then kills the whole process
// group: an npm-installed Codex runs a node shim whose native child would
// otherwise survive. It returns within the grace plus cmd.WaitDelay.
func stopCodexAppServer(cmd *exec.Cmd, stdin io.Closer) {
	_ = stdin.Close()
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	grace := time.NewTimer(codexAppServerShutdownGrace)
	defer grace.Stop()
	select {
	case <-exited:
	case <-grace.C:
	}
	// Also after a clean exit: a grandchild in the group may still run.
	_ = killCodexAppServerProcessGroup(cmd)
	<-exited
}

func (r *CodexAppServerRateLimitReader) exchange(ctx context.Context, stdin io.Writer, messages <-chan codexRPCMessage) (json.RawMessage, error) {
	initialize := map[string]any{
		"id": 1, "method": "initialize",
		"params": map[string]any{"clientInfo": map[string]any{"name": "traceary", "title": "Traceary", "version": r.clientVersion}},
	}
	if err := writeCodexRPC(stdin, initialize); err != nil {
		return nil, err
	}
	if _, err := awaitCodexRPCResponse(ctx, messages, codexInitializeRequestID); err != nil {
		return nil, err
	}
	if err := writeCodexRPC(stdin, map[string]any{"method": "initialized"}); err != nil {
		return nil, err
	}
	if err := writeCodexRPC(stdin, map[string]any{"id": 2, "method": "account/rateLimits/read"}); err != nil {
		return nil, err
	}
	return awaitCodexRPCResponse(ctx, messages, codexRateLimitsRequestID)
}

type codexRPCMessage struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Data *struct {
			Reason string `json:"reason"`
		} `json:"data"`
	} `json:"error"`
	invalid bool
}

func writeCodexRPC(stdin io.Writer, message map[string]any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return quotaReadError(application.QuotaReadErrorProtocol)
	}
	if _, err := stdin.Write(append(data, '\n')); err != nil {
		return quotaReadError(application.QuotaReadErrorProtocol)
	}
	return nil
}

// readCodexRPCMessages forwards bounded JSONL messages and closes the channel
// at EOF, on an oversized line, or after the message budget.
func readCodexRPCMessages(ctx context.Context, stdout io.Reader, out chan<- codexRPCMessage) {
	defer close(out)
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for count := 0; count < maxCodexAppServerMessages; count++ {
		line, err := readBoundedLine(reader, maxCodexAppServerLineBytes)
		if err != nil {
			return
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var message codexRPCMessage
		if json.Unmarshal(line, &message) != nil {
			message = codexRPCMessage{invalid: true}
		}
		select {
		case out <- message:
		case <-ctx.Done():
			return
		}
	}
}

var errCodexLineTooLong = errors.New("app-server line exceeds limit")

func readBoundedLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, isPrefix, err := reader.ReadLine()
		if err != nil {
			return nil, err //nolint:wrapcheck // EOF/IO terminate the reader loop and are never surfaced
		}
		line = append(line, chunk...)
		if len(line) > limit {
			return nil, errCodexLineTooLong
		}
		if !isPrefix {
			return line, nil
		}
	}
}

func awaitCodexRPCResponse(ctx context.Context, messages <-chan codexRPCMessage, id string) (json.RawMessage, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, quotaReadError(application.QuotaReadErrorTimeout)
		case message, ok := <-messages:
			if !ok || message.invalid {
				return nil, quotaReadError(application.QuotaReadErrorProtocol)
			}
			if string(bytes.TrimSpace(message.ID)) != id {
				// Notifications (including account/rateLimits/updated) and
				// unrelated responses are skipped; only the reply is trusted.
				continue
			}
			if message.Error != nil {
				if message.Error.Data != nil && message.Error.Data.Reason == "usageUnavailable" {
					return nil, quotaReadError(application.QuotaReadErrorUsageUnavailable)
				}
				return nil, quotaReadError(application.QuotaReadErrorRequestFailed)
			}
			if len(message.Result) == 0 {
				return nil, quotaReadError(application.QuotaReadErrorProtocol)
			}
			return message.Result, nil
		}
	}
}

type codexRateLimitWindow struct {
	UsedPercent        *float64 `json:"usedPercent"`
	WindowDurationMins *int64   `json:"windowDurationMins"`
	ResetsAt           *float64 `json:"resetsAt"`
}

type codexRateLimitSnapshot struct {
	LimitID   *string               `json:"limitId"`
	Primary   *codexRateLimitWindow `json:"primary"`
	Secondary *codexRateLimitWindow `json:"secondary"`
}

type codexRateLimitsResult struct {
	RateLimits          *codexRateLimitSnapshot            `json:"rateLimits"`
	RateLimitsByLimitID map[string]*codexRateLimitSnapshot `json:"rateLimitsByLimitId"`
}

// codexWindowReadings turns the rateLimits result into one reading per
// window. The bucket is "<limitId>:<window>" ("weekly", "five_hour", or
// "<minutes>m" for an undocumented duration) so two windows of the same limit
// never collide. A window without windowDurationMins cannot be identified
// and is skipped, as is a second window with a duplicate duration.
func codexWindowReadings(raw json.RawMessage) ([]application.QuotaReading, error) {
	var result codexRateLimitsResult
	if json.Unmarshal(raw, &result) != nil {
		return nil, quotaReadError(application.QuotaReadErrorProtocol)
	}
	snapshots := map[string]*codexRateLimitSnapshot{}
	if len(result.RateLimitsByLimitID) > 0 {
		for key, snapshot := range result.RateLimitsByLimitID {
			snapshots[key] = snapshot
		}
	} else if result.RateLimits != nil {
		key := "codex"
		if result.RateLimits.LimitID != nil && *result.RateLimits.LimitID != "" {
			key = *result.RateLimits.LimitID
		}
		snapshots[key] = result.RateLimits
	}
	keys := make([]string, 0, len(snapshots))
	for key := range snapshots {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	readings := []application.QuotaReading{}
	for _, key := range keys {
		snapshot := snapshots[key]
		if snapshot == nil {
			continue
		}
		seen := map[string]bool{}
		for _, window := range []*codexRateLimitWindow{snapshot.Primary, snapshot.Secondary} {
			if window == nil || window.WindowDurationMins == nil || *window.WindowDurationMins <= 0 {
				continue
			}
			kind, label := classifyCodexWindow(*window.WindowDurationMins)
			bucket, err := types.QuotaBucketOf(key + ":" + label)
			if err != nil || seen[label] {
				continue
			}
			seen[label] = true
			readings = append(readings, application.QuotaReading{
				Bucket:           bucket,
				Window:           kind,
				RemainingPercent: remainingFromUsed(window.UsedPercent),
				ResetsAt:         unixSecondsTime(window.ResetsAt),
			})
		}
	}
	return readings, nil
}

// classifyCodexWindow maps a window duration to its kind and bucket label.
func classifyCodexWindow(minutes int64) (types.QuotaWindow, string) {
	switch minutes {
	case codexWeeklyWindowMinutes:
		return types.QuotaWindowWeekly, string(types.QuotaWindowWeekly)
	case codexFiveHourWindowMinutes:
		return types.QuotaWindowFiveHour, string(types.QuotaWindowFiveHour)
	default:
		return types.QuotaWindowUnclassified, strconv.FormatInt(minutes, 10) + "m"
	}
}
