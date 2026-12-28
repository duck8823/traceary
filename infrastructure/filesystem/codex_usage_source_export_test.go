package filesystem

import "github.com/duck8823/traceary/application"

func NewCodexUsageSourceForTest(
	userHomeDir func() (string, error),
	maxReadBytes int64,
	maxLineBytes int,
) application.CodexUsageSource {
	source := newCodexUsageSourceWithHomeDir(userHomeDir)
	source.limits.bytes = maxReadBytes
	source.limits.lineBytes = maxLineBytes
	return source
}
