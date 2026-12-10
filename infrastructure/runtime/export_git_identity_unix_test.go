//go:build unix

package runtime

import "time"

// GitIdentitySpawnsForTest reports how many Git identity probes ran uncached.
func GitIdentitySpawnsForTest() uint64 { return gitIdentityProbes.Load() }

// ResetGitIdentityCacheForTest forgets memoized Git identities.
func ResetGitIdentityCacheForTest() { gitIdentities.reset() }

// SetGitIdentityTTLForTest bounds memoization age and returns a restore func.
func SetGitIdentityTTLForTest(ttl time.Duration) func() {
	gitIdentities.mu.Lock()
	previous := gitIdentities.ttl
	gitIdentities.ttl = ttl
	gitIdentities.mu.Unlock()
	return func() {
		gitIdentities.mu.Lock()
		gitIdentities.ttl = previous
		gitIdentities.mu.Unlock()
	}
}
