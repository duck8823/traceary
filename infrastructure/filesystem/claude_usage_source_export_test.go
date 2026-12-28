package filesystem

import "github.com/duck8823/traceary/application"

func NewClaudeUsageSourceForTest(
	userHomeDir func() (string, error),
	maxReadBytes int64,
	maxLineBytes int,
) application.ClaudeUsageSource {
	source := newClaudeUsageSourceWithHomeDir(userHomeDir)
	source.limits.bytes = maxReadBytes
	source.limits.lineBytes = maxLineBytes
	return source
}
