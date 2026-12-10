//go:build unix

package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Git identity memoization bounds. The memo only skips re-running
// `git rev-parse` for unchanged on-disk Git pointers; every ownership, inode and
// membership check in RegistryResolver still runs on each resolution.
const (
	gitIdentityTTL          = 5 * time.Second
	maxGitIdentities        = 64
	maxGitIdentityFileBytes = 64 * 1024
)

var (
	gitIdentities     = &gitIdentityCache{ttl: gitIdentityTTL, entries: map[string]gitIdentityEntry{}}
	gitIdentityProbes atomic.Uint64
)

// gitEvidence fingerprints every on-disk input that decides the
// `--show-toplevel` / `--git-common-dir` answer for one canonical path.
type gitEvidence struct {
	digest string
	common string
}

type gitIdentityEntry struct {
	evidence    gitEvidence
	top, common string
	at          time.Time
}

type gitIdentityCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]gitIdentityEntry
}

func (c *gitIdentityCache) lookup(path string, evidence gitEvidence) (string, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[path]
	if !ok || entry.evidence != evidence || time.Since(entry.at) >= c.ttl {
		return "", "", false
	}
	return entry.top, entry.common, true
}

func (c *gitIdentityCache) store(path string, evidence gitEvidence, top, common string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[path]; !ok && len(c.entries) >= maxGitIdentities {
		clear(c.entries)
	}
	c.entries[path] = gitIdentityEntry{evidence: evidence, top: top, common: common, at: time.Now()}
}

func (c *gitIdentityCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

// gitIdentityEvidenceMatches confirms the fingerprinted common directory is
// the one Git reported, so the fingerprint covered the files Git really read.
func gitIdentityEvidenceMatches(evidence gitEvidence, common string) bool {
	resolved, err := canonical(evidence.common)
	return err == nil && resolved == common
}

// gitIdentityEvidence returns false when the layout is not one this memo
// understands (symlinked or oversized pointers, unreadable files); callers
// then always ask Git.
func gitIdentityEvidence(path string) (gitEvidence, bool) {
	e := evidenceWriter{h: sha256.New()}
	e.node(path)
	dotGit := filepath.Join(path, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return gitEvidence{}, false
	}
	var gitDir string
	switch {
	case info.IsDir():
		e.node(dotGit)
		gitDir = dotGit
	case info.Mode().IsRegular():
		pointer, ok := e.content(dotGit)
		if !ok {
			return gitEvidence{}, false
		}
		target, found := strings.CutPrefix(strings.TrimSpace(pointer), "gitdir:")
		if !found {
			return gitEvidence{}, false
		}
		gitDir = resolvePointer(path, strings.TrimSpace(target))
		e.node(gitDir)
	default:
		return gitEvidence{}, false
	}
	commonPointer := ""
	for _, name := range []string{"HEAD", "config", "config.worktree", "gitdir", "commondir"} {
		value, ok := e.content(filepath.Join(gitDir, name))
		if !ok {
			return gitEvidence{}, false
		}
		if name == "commondir" {
			commonPointer = strings.TrimSpace(value)
		}
	}
	common := gitDir
	if commonPointer != "" {
		common = resolvePointer(gitDir, commonPointer)
	}
	e.node(common)
	e.node(filepath.Join(common, "objects"))
	e.node(filepath.Join(common, "refs"))
	if _, ok := e.content(filepath.Join(common, "config")); !ok || e.failed {
		return gitEvidence{}, false
	}
	return gitEvidence{digest: hex.EncodeToString(e.h.Sum(nil)), common: common}, true
}

func resolvePointer(base, target string) string {
	if !filepath.IsAbs(target) {
		target = filepath.Join(base, target)
	}
	return filepath.Clean(target)
}

type evidenceWriter struct {
	h      hash.Hash
	failed bool
}

// node records identity (device/inode/type/owner) but not timestamps, so
// ordinary edits inside a worktree do not invalidate the memo.
func (e *evidenceWriter) node(path string) {
	info, err := os.Lstat(path)
	if err != nil {
		_, _ = fmt.Fprintf(e.h, "node %q absent\n", path)
		return
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		e.failed = true
		return
	}
	_, _ = fmt.Fprintf(e.h, "node %q %d:%d:%o:%d\n", path, stat.Dev, stat.Ino, uint32(info.Mode()), stat.Uid)
}

// content records identity plus full bytes of a small pointer/config file.
// A missing file is evidence too; anything else non-regular is not cacheable.
func (e *evidenceWriter) content(path string) (string, bool) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		_, _ = fmt.Fprintf(e.h, "file %q absent\n", path)
		return "", true
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxGitIdentityFileBytes {
		e.failed = true
		return "", false
	}
	// O_NONBLOCK keeps a FIFO swapped in after Lstat from blocking the open;
	// the fstat check below then rejects anything that is not the same
	// regular file Lstat saw.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		e.failed = true
		return "", false
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		e.failed = true
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxGitIdentityFileBytes+1))
	if err != nil || len(data) > maxGitIdentityFileBytes {
		e.failed = true
		return "", false
	}
	e.node(path)
	_, _ = fmt.Fprintf(e.h, "bytes %d\n", len(data))
	_, _ = e.h.Write(data)
	return string(data), true
}
