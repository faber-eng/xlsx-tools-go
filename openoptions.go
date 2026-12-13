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
}

func WithMaxUncompressedBytes(limit int64) OpenOption {
	return func(settings *openSettings) {
		settings.maxUncompressedBytes = limit
		settings.hasMaxUncompressed = true
	}
}

func resolveOpenOptions(options []OpenOption) (*inflateBudget, error) {
	var settings openSettings
	for _, apply := range options {
		apply(&settings)
	}
	if !settings.hasMaxUncompressed {
		return nil, nil
	}
	if settings.maxUncompressedBytes < 0 {
		return nil, errors.New("xlsx: MaxUncompressedBytes must be a number of bytes, 0 or more")
	}
	budget := &inflateBudget{limit: settings.maxUncompressedBytes}
	budget.remaining.Store(settings.maxUncompressedBytes)
	return budget, nil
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
