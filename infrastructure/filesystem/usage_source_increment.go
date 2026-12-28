package filesystem

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application"
)

const (
	// defaultUsageIncrementBytes and defaultUsageIncrementSamples bound one read.
	// They limit the work of one hook delivery, not the transcript's size: the
	// next delivery continues from the saved cursor.
	defaultUsageIncrementBytes   int64 = 64 * 1024 * 1024
	defaultUsageIncrementSamples       = 1000
	usageFingerprintWindow       int64 = 4 * 1024
)

type usageIncrementLimits struct {
	bytes     int64
	lineBytes int
	samples   int
}

// usageLineParser consumes one complete transcript line at a time. An error
// means the line can never be parsed by this version. The parser must leave its
// state unchanged in that case, because the cursor stays in front of the line.
type usageLineParser interface {
	consume(line []byte) error
	sampleCount() int
}

type usageIncrement struct {
	offset        int64
	pendingBytes  int64
	blockedReason string
	// unterminated reports trailing bytes that are not a complete record yet.
	unterminated bool
}

var errUsageLineTooLong = errors.New("usage source line exceeds limit")

// resumeUsageOffset returns the offset to continue from, or zero when the file
// was replaced or truncated since the cursor was saved.
func resumeUsageOffset(file io.ReaderAt, size int64, cursor application.UsageSourceCursor) (int64, error) {
	if cursor.Offset <= 0 || cursor.Offset > size {
		return 0, nil
	}
	fingerprint, err := usageFingerprint(file, cursor.Offset)
	if err != nil {
		return 0, err
	}
	if fingerprint != cursor.Fingerprint {
		return 0, nil
	}
	return cursor.Offset, nil
}

// usageFingerprint identifies the bytes before offset by their first and last
// window. Hashing the whole prefix would cost as much as reading it again.
func usageFingerprint(file io.ReaderAt, offset int64) (string, error) {
	window := min(offset, usageFingerprintWindow)
	digest := sha256.New()
	for _, start := range []int64{0, offset - window} {
		if _, err := io.Copy(digest, io.NewSectionReader(file, start, window)); err != nil {
			return "", xerrors.Errorf("failed to fingerprint usage source")
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// readUsageIncrement feeds complete lines from offset to the parser until the
// source ends, a limit is reached, or a line cannot be parsed.
func readUsageIncrement(
	ctx context.Context,
	file io.ReaderAt,
	size, offset int64,
	limits usageIncrementLimits,
	parser usageLineParser,
) (usageIncrement, error) {
	reader := bufio.NewReaderSize(io.NewSectionReader(file, offset, size-offset), 64*1024)
	result := usageIncrement{offset: offset}
	for result.offset < size {
		if err := ctx.Err(); err != nil {
			return usageIncrement{}, xerrors.Errorf("usage source read canceled: %w", err)
		}
		if result.offset-offset >= limits.bytes || parser.sampleCount() >= limits.samples {
			result.pendingBytes = size - result.offset
			return result, nil
		}
		line, terminated, err := readUsageLine(reader, limits.lineBytes)
		if errors.Is(err, errUsageLineTooLong) {
			return blockedUsageIncrement(result, size, xerrors.Errorf("line exceeds %d-byte limit", limits.lineBytes)), nil
		}
		if err != nil {
			return usageIncrement{}, err
		}
		// A final line without a newline may still be being written.
		if !terminated && !json.Valid(line) {
			result.unterminated = true
			return result, nil
		}
		if record := bytes.TrimSpace(line); len(record) > 0 {
			if err := parser.consume(record); err != nil {
				return blockedUsageIncrement(result, size, err), nil
			}
		}
		result.offset += int64(len(line))
	}
	return result, nil
}

func blockedUsageIncrement(result usageIncrement, size int64, cause error) usageIncrement {
	result.pendingBytes = size - result.offset
	result.blockedReason = xerrors.Errorf("%v at byte %d", cause, result.offset).Error()
	return result
}

// readUsageLine returns the next line including its newline. The section reader
// ends at the size observed at open, so EOF only means the last line has no
// newline yet.
func readUsageLine(reader *bufio.Reader, maxBytes int) ([]byte, bool, error) {
	var line []byte
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(line)+len(fragment) > maxBytes {
			return nil, false, errUsageLineTooLong
		}
		switch {
		case err == nil && line == nil:
			return fragment, true, nil
		case err == nil:
			return append(line, fragment...), true, nil
		case errors.Is(err, bufio.ErrBufferFull):
			line = append(line, fragment...)
		case errors.Is(err, io.EOF):
			return append(line, fragment...), false, nil
		default:
			return nil, false, xerrors.Errorf("failed to read usage source")
		}
	}
}

// usageProgress builds the saved position after one increment.
func usageProgress(file io.ReaderAt, increment usageIncrement, parserState any) (application.UsageSourceProgress, error) {
	state, err := json.Marshal(parserState)
	if err != nil {
		return application.UsageSourceProgress{}, xerrors.Errorf("failed to encode usage parser state: %w", err)
	}
	fingerprint, err := usageFingerprint(file, increment.offset)
	if err != nil {
		return application.UsageSourceProgress{}, err
	}
	return application.UsageSourceProgress{
		Cursor: application.UsageSourceCursor{
			Offset: increment.offset, Fingerprint: fingerprint, ParserState: string(state),
		},
		PendingBytes:  increment.pendingBytes,
		BlockedReason: increment.blockedReason,
	}, nil
}
