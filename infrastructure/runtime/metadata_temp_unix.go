//go:build unix

package runtime

import (
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
	"golang.org/x/xerrors"

	domain "github.com/duck8823/traceary/domain/runtime"
)

// metadataTempPrefix names the atomic-write copy that writeMetadataChecked
// creates beside its target. The suffix is exactly 16 random bytes in lowercase hex.
const metadataTempPrefix = ".registry-"
const metadataTempHexLen = 32

// maxMetadataTempScan bounds the directory walk that looks for interrupted
// writes. Runtime roots hold at most a few known entries; a larger directory is
// not one this store produced and fails closed instead of being walked unbounded.
const maxMetadataTempScan = 1024

// metadataTempName reports whether name is exactly the shape this store
// writes. Anything merely similar stays unknown and is never removed.
func metadataTempName(name string) bool {
	suffix, ok := strings.CutPrefix(name, metadataTempPrefix)
	if !ok || len(suffix) != metadataTempHexLen {
		return false
	}
	for _, c := range []byte(suffix) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

type metadataTemp struct {
	name  string
	stamp unix.Stat_t
}

// metadataTemps lists the entries of dir that carry the exact temporary name
// pattern, with their unfollowed attributes. Other entries are ignored here;
// each caller keeps its own inventory policy for them.
func metadataTemps(dir int) ([]metadataTemp, error) {
	// A fresh open description keeps its own offset; a dup would share and
	// advance the caller's directory position before its own inventory walk.
	copied, err := unix.Openat(dir, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, xerrors.Errorf("open runtime metadata directory: %w", domain.ErrUnsafe)
	}
	file := os.NewFile(uintptr(copied), "runtime metadata temporaries")
	defer func() { _ = file.Close() }()
	names, err := file.Readdirnames(maxMetadataTempScan + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, xerrors.Errorf("list runtime metadata directory: %w", domain.ErrUnsafe)
	}
	if len(names) > maxMetadataTempScan {
		return nil, domain.ErrLimit
	}
	var temps []metadataTemp
	for _, name := range names {
		if !metadataTempName(name) {
			continue
		}
		var stamp unix.Stat_t
		if err = unix.Fstatat(dir, name, &stamp, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return nil, xerrors.Errorf("inspect runtime metadata temporary: %w", domain.ErrUnsafe)
		}
		temps = append(temps, metadataTemp{name: name, stamp: stamp})
	}
	return temps, nil
}

// recoverInterruptedWrites removes atomic-write copies left by a writer that
// died between create and rename. It must run under the store lock: every
// writer creates its temporary only while holding that lock, so any temporary
// visible to the lock holder is provably orphaned. Only an owner-private (euid,
// 0600, single link) regular file with the exact name is removed; if any
// matching name fails that proof nothing is removed and the root is rejected.
func (s *RegistryStore) recoverInterruptedWrites(dir int) error {
	temps, err := metadataTemps(dir)
	if err != nil {
		return err
	}
	for _, temp := range temps {
		if !privateRegular(temp.stamp) {
			return xerrors.Errorf("verify interrupted runtime metadata temporary: %w", domain.ErrUnsafe)
		}
	}
	if len(temps) == 0 {
		return nil
	}
	if err = s.verifyRoot(dir); err != nil {
		return err
	}
	for _, temp := range temps {
		var current unix.Stat_t
		if err = unix.Fstatat(dir, temp.name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil || !privateRegular(current) || current.Dev != temp.stamp.Dev || current.Ino != temp.stamp.Ino {
			return domain.ErrChanged
		}
		if err = unix.Unlinkat(dir, temp.name, 0); err != nil {
			return xerrors.Errorf("remove interrupted runtime metadata temporary: %w", domain.ErrUnsafe)
		}
	}
	if err = unix.Fsync(dir); err != nil {
		return xerrors.Errorf("sync runtime metadata directory: %w", domain.ErrUnsafe)
	}
	return nil
}
