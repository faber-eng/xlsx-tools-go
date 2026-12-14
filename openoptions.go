package xlsx

import (
	"errors"
	"fmt"
	"sync/atomic"
)

type OpenOption func(*openSettings)

type openSettings struct {
	maxUncompressedBytes int64
	hasMaxUncompressed   bool
	maxSourceBytes       int64
	hasMaxSource         bool
}

func WithMaxUncompressedBytes(limit int64) OpenOption {
	return func(settings *openSettings) {
		settings.maxUncompressedBytes = limit
		settings.hasMaxUncompressed = true
	}
}

func WithMaxSourceBytes(limit int64) OpenOption {
	return func(settings *openSettings) {
		settings.maxSourceBytes = limit
		settings.hasMaxSource = true
	}
}

type openLimits struct {
	inflate      *inflateBudget
	reads        *readBudget
	maxSource    int64
	hasMaxSource bool
}

func resolveOpenOptions(options []OpenOption) (openLimits, error) {
	var settings openSettings
	for _, apply := range options {
		apply(&settings)
	}
	var limits openLimits
	if settings.hasMaxUncompressed {
		if settings.maxUncompressedBytes < 0 {
			return limits, errors.New("xlsx: MaxUncompressedBytes must be a number of bytes, 0 or more")
		}
		limits.inflate = &inflateBudget{limit: settings.maxUncompressedBytes}
		limits.inflate.remaining.Store(settings.maxUncompressedBytes)
		limits.reads = &readBudget{limit: settings.maxUncompressedBytes}
		limits.reads.remaining.Store(settings.maxUncompressedBytes)
	}
	if settings.hasMaxSource {
		if settings.maxSourceBytes < 0 {
			return limits, errors.New("xlsx: MaxSourceBytes must be a number of bytes, 0 or more")
		}
		limits.maxSource = settings.maxSourceBytes
		limits.hasMaxSource = true
	}
	return limits, nil
}

func (l openLimits) checkSourceSize(size int64) error {
	if l.hasMaxSource && size > l.maxSource {
		return l.sourceExceeded()
	}
	return nil
}

func (l openLimits) sourceExceeded() error {
	return readError(CodeLimit, fmt.Sprintf("The source is larger than %d bytes. This is the MaxSourceBytes limit.", l.maxSource))
}

type inflateBudget struct {
	limit     int64
	remaining atomic.Int64
}

func (b *inflateBudget) exceeded() error {
	return readError(CodeLimit, fmt.Sprintf("The zip entries inflate to more than %d bytes. This is the MaxUncompressedBytes limit.", b.limit))
}

func (b *inflateBudget) allows(size uint64) bool {
	remaining := b.remaining.Load()
	return remaining >= 0 && size <= uint64(remaining)
}

func (b *inflateBudget) spend(count int) bool {
	return b.remaining.Add(-int64(count)) >= 0
}

type readBudget struct {
	limit     int64
	remaining atomic.Int64
}

func (b *readBudget) exceeded() error {
	return readError(CodeLimit, fmt.Sprintf("The reader read more than %d bytes from the .xls streams. This is the MaxUncompressedBytes limit.", b.limit))
}

func (b *readBudget) spend(count int) error {
	if b == nil {
		return nil
	}
	if b.remaining.Add(-int64(count)) < 0 {
		return b.exceeded()
	}
	return nil
}
