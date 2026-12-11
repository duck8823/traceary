package filesystem_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/duck8823/traceary/application"
	"github.com/duck8823/traceary/domain/types"
	"github.com/duck8823/traceary/infrastructure/filesystem"
)

const (
	fakeCodexModeEnv   = "TRACEARY_TEST_FAKE_CODEX_APP_SERVER"
	fakeCodexMarkerEnv = "TRACEARY_TEST_FAKE_CODEX_MARKER"
)

const fakeCodexSingleReply = `{"id":2,"result":{"accountId":"acct-private","planType":"pro","rateLimits":{"limitId":null,"primary":{"usedPercent":12,"windowDurationMins":300,"resetsAt":1765400000},"secondary":{"usedPercent":40,"windowDurationMins":10080,"resetsAt":1765900000}},"rateLimitsByLimitId":null}}`

// TestFakeCodexAppServer is not a test: when re-executed with the mode env it
// acts as a fake `codex app-server` JSON-RPC peer over stdio. It never runs
// the real Codex binary.
func TestFakeCodexAppServer(t *testing.T) {
	mode := os.Getenv(fakeCodexModeEnv)
	if mode == "" {
		t.Skip("helper process only")
	}
	os.Exit(runFakeCodexAppServer(mode))
}

func runFakeCodexAppServer(mode string) int {
	in := bufio.NewScanner(os.Stdin)
	out := os.Stdout
	next := func() map[string]any {
		if !in.Scan() {
			os.Exit(4)
		}
		var message map[string]any
		if json.Unmarshal(in.Bytes(), &message) != nil {
			os.Exit(5)
		}
		return message
	}
	if mode == "hang" {
		time.Sleep(time.Minute)
		return 0
	}
	if mode == "exit" {
		return 1
	}
	if mode == "shim" {
		return runFakeCodexShim()
	}
	if message := next(); message["method"] != "initialize" {
		return 3
	}
	_, _ = fmt.Fprintln(out, `{"id":1,"result":{"userAgent":"fake"}}`)
	if message := next(); message["method"] != "initialized" {
		return 3
	}
	message := next()
	if message["method"] != "account/rateLimits/read" {
		return 3
	}
	if _, hasParams := message["params"]; hasParams {
		return 3
	}
	// A notification before the reply must be skipped.
	_, _ = fmt.Fprintln(out, `{"method":"account/rateLimits/updated","params":{"rateLimits":{"primary":{"usedPercent":99,"windowDurationMins":10080}}}}`)
	switch mode {
	case "single", "linger":
		_, _ = fmt.Fprintln(out, fakeCodexSingleReply)
	case "eof-exit":
		_, _ = fmt.Fprintln(out, fakeCodexSingleReply)
		for in.Scan() {
		}
		_ = os.WriteFile(os.Getenv(fakeCodexMarkerEnv), []byte("stdin closed"), 0o600)
		return 0
	case "other-id-first":
		// A response to another request must not be taken for the reply.
		_, _ = fmt.Fprintln(out, `{"id":1,"result":{"rateLimits":{"primary":{"usedPercent":99,"windowDurationMins":300,"resetsAt":1765400000}}}}`)
		_, _ = fmt.Fprintln(out, fakeCodexSingleReply)
	case "long-line":
		// A valid reply padded past the line limit must be refused.
		_, _ = fmt.Fprintln(out, `{"id":2,"result":{"pad":"`+strings.Repeat("x", 1<<20)+`","rateLimits":{"primary":{"usedPercent":12,"windowDurationMins":300,"resetsAt":1765400000}}}}`)
	case "by-limit":
		_, _ = fmt.Fprintln(out, `{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":1,"windowDurationMins":10080}},"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":25,"windowDurationMins":10080,"resetsAt":null},"secondary":null},"codex_other":{"limitId":"codex_other","primary":{"usedPercent":5,"windowDurationMins":300,"resetsAt":1765400000},"secondary":null}}}}`)
	case "usage-unavailable":
		_, _ = fmt.Fprintln(out, `{"id":2,"error":{"code":-32600,"message":"no","data":{"reason":"usageUnavailable"}}}`)
	case "garbage":
		_, _ = fmt.Fprintln(out, `not json at all`)
	}
	if mode == "linger" {
		// Ignores stdin EOF, like a server that never exits on its own.
		time.Sleep(time.Minute)
	}
	time.Sleep(5 * time.Second)
	return 0
}

// runFakeCodexShim acts like the npm node shim: it starts the real server as
// a child that inherits stdio, records the child's pid, and waits for it.
func runFakeCodexShim() int {
	child := exec.Command(os.Args[0], "-test.run=^TestFakeCodexAppServer$") //nolint:gosec // re-executes the test binary itself
	child.Env = append(os.Environ(), fakeCodexModeEnv+"=linger")
	child.Stdin, child.Stdout = os.Stdin, os.Stdout
	if err := child.Start(); err != nil {
		return 6
	}
	if err := os.WriteFile(os.Getenv(fakeCodexMarkerEnv), []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
		return 7
	}
	_ = child.Wait()
	return 0
}

func fakeCodexReader(t *testing.T, mode string) *filesystem.CodexAppServerRateLimitReader {
	t.Helper()
	t.Setenv(fakeCodexModeEnv, mode)
	return filesystem.NewCodexAppServerRateLimitReaderWithCommand(os.Args[0], []string{"-test.run=^TestFakeCodexAppServer$"}, "test")
}

func TestCodexAppServerRateLimitReader_ReadsEveryWindowByDuration(t *testing.T) {
	tests := []struct {
		mode string
		want []application.QuotaReading
	}{
		{mode: "single", want: []application.QuotaReading{
			{
				Bucket: "codex:five_hour", Window: types.QuotaWindowFiveHour,
				RemainingPercent: types.Some(88.0), ResetsAt: types.Some(time.Unix(1765400000, 0).UTC()),
			},
			{
				Bucket: "codex:weekly", Window: types.QuotaWindowWeekly,
				RemainingPercent: types.Some(60.0), ResetsAt: types.Some(time.Unix(1765900000, 0).UTC()),
			},
		}},
		{mode: "by-limit", want: []application.QuotaReading{
			{
				Bucket: "codex:weekly", Window: types.QuotaWindowWeekly,
				RemainingPercent: types.Some(75.0), ResetsAt: types.None[time.Time](),
			},
			{
				Bucket: "codex_other:five_hour", Window: types.QuotaWindowFiveHour,
				RemainingPercent: types.Some(95.0), ResetsAt: types.Some(time.Unix(1765400000, 0).UTC()),
			},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			got, err := fakeCodexReader(t, tt.mode).ReadWindows(context.Background())
			if err != nil {
				t.Fatalf("ReadWindows() error = %v", err)
			}
			if diff := cmp.Diff(tt.want, got, quotaCmpOptions()); diff != "" {
				t.Fatalf("ReadWindows() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCodexAppServerRateLimitReader_TakesOnlyTheReplyToItsRequest(t *testing.T) {
	got, err := fakeCodexReader(t, "other-id-first").ReadWindows(context.Background())
	if err != nil {
		t.Fatalf("ReadWindows() error = %v", err)
	}
	want := []application.QuotaReading{
		{Bucket: "codex:five_hour", Window: types.QuotaWindowFiveHour, RemainingPercent: types.Some(88.0), ResetsAt: types.Some(time.Unix(1765400000, 0).UTC())},
		{Bucket: "codex:weekly", Window: types.QuotaWindowWeekly, RemainingPercent: types.Some(60.0), ResetsAt: types.Some(time.Unix(1765900000, 0).UTC())},
	}
	if diff := cmp.Diff(want, got, quotaCmpOptions()); diff != "" {
		t.Fatalf("ReadWindows() mismatch (-want +got):\n%s", diff)
	}
}

// The app-server gets EOF on stdin before it is stopped, so it can exit on
// its own.
func TestCodexAppServerRateLimitReader_ClosesStdinBeforeStopping(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	t.Setenv(fakeCodexMarkerEnv, marker)
	if _, err := fakeCodexReader(t, "eof-exit").ReadWindows(context.Background()); err != nil {
		t.Fatalf("ReadWindows() error = %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "stdin closed" {
		t.Fatalf("app-server did not see stdin EOF before it was stopped: %q, %v", data, err)
	}
}

func TestCodexAppServerRateLimitReader_ClassifiesFailures(t *testing.T) {
	tests := []struct {
		mode    string
		timeout time.Duration
		want    string
	}{
		{mode: "usage-unavailable", timeout: 5 * time.Second, want: application.QuotaReadErrorUsageUnavailable},
		{mode: "garbage", timeout: 5 * time.Second, want: application.QuotaReadErrorProtocol},
		{mode: "long-line", timeout: 5 * time.Second, want: application.QuotaReadErrorProtocol},
		{mode: "exit", timeout: 5 * time.Second, want: application.QuotaReadErrorProtocol},
		{mode: "hang", timeout: 300 * time.Millisecond, want: application.QuotaReadErrorTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), tt.timeout)
			defer cancel()
			started := time.Now()
			_, err := fakeCodexReader(t, tt.mode).ReadWindows(ctx)
			if got := application.QuotaReadErrorCode(err); got != tt.want {
				t.Fatalf("ReadWindows() error = %v, want code %s", err, tt.want)
			}
			if elapsed := time.Since(started); elapsed > tt.timeout+3*time.Second {
				t.Fatalf("ReadWindows() took %s", elapsed)
			}
		})
	}
}

func TestCodexAppServerRateLimitReader_SpawnFailure(t *testing.T) {
	t.Parallel()
	reader := filesystem.NewCodexAppServerRateLimitReaderWithCommand("/nonexistent/traceary-test-codex", nil, "test")
	_, err := reader.ReadWindows(context.Background())
	if got := application.QuotaReadErrorCode(err); got != application.QuotaReadErrorSpawnFailed {
		t.Fatalf("ReadWindows() error = %v", err)
	}
}
