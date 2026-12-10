//go:build darwin || linux

package runtime

import "testing"

// CrashMetadataWriteForTest SIGKILLs a separate writer between its durable
// temporary copy and rename, and returns the copy it left in root.
func CrashMetadataWriteForTest(t *testing.T, root, target string) string {
	t.Helper()
	return crashMetadataWrite(t, root, target)
}
