package xlsx

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
)

type OpenOption func(*openSettings)

type openSettings struct {
	maxUncompressedBytes int64
	hasMaxUncompressed   bool
	maxSourceBytes       int64
	hasMaxSource         bool
	maxText              int64
	hasMaxText           bool
	textUnit             textUnit
	maxCells             int64
	hasMaxCells          bool
	encoding             string
	hasEncoding          bool
	defaultText          int64
	defaultCells         int64
	defaultOutput        int64
	password             string
	hasPassword          bool
}

func WithPassword(password string) OpenOption {
	return func(settings *openSettings) {
		settings.password = password
		settings.hasPassword = true
	}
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

func WithMaxTextBytes(limit int64) OpenOption {
	return func(settings *openSettings) {
		settings.maxText = limit
		settings.hasMaxText = true
		settings.textUnit = unitBytes
	}
}

func WithMaxTextChars(limit int64) OpenOption {
	return func(settings *openSettings) {
		settings.maxText = limit
		settings.hasMaxText = true
		settings.textUnit = unitUTF16
	}
}

func WithMaxCells(limit int64) OpenOption {
	return func(settings *openSettings) {
		settings.maxCells = limit
		settings.hasMaxCells = true
	}
}

func withDefaultLimits(textBytes, cells, outputBytes int64) OpenOption {
	return func(settings *openSettings) {
		settings.defaultText = textBytes
		settings.defaultCells = cells
		settings.defaultOutput = outputBytes
	}
}

func WithEncoding(label string) OpenOption {
	return func(settings *openSettings) {
		settings.encoding = label
		settings.hasEncoding = true
	}
}

type openLimits struct {
	encoding     textEncoding
	cells        *cellBudget
	inflate      *inflateBudget
	reads        *readBudget
	text         *textBudget
	maxSource    int64
	hasMaxSource bool
	outputBytes  int64
	password     string
}

func resolveOpenOptions(options []OpenOption) (openLimits, error) {
	var settings openSettings
	for _, apply := range options {
		apply(&settings)
	}
	var limits openLimits
	if settings.hasPassword {
		if err := checkPassword(settings.password); err != nil {
			return limits, err
		}
		limits.password = settings.password
	}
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
	text, textByDefault := settings.maxText, !settings.hasMaxText
	if textByDefault {
		text = defaultOr(settings.defaultText, defaultMaxTextBytes)
	}
	if text < 0 {
		return limits, errors.New("xlsx: MaxTextBytes and MaxTextChars must be a number of 0 or more")
	}
	if text != math.MaxInt64 {
		limits.text = newTextBudget(text, settings.textUnit, textByDefault)
	}
	cells, cellsByDefault := settings.maxCells, !settings.hasMaxCells
	if cellsByDefault {
		cells = defaultOr(settings.defaultCells, defaultMaxCells)
	}
	if cells < 0 {
		return limits, errors.New("xlsx: MaxCells must be a number of cells, 0 or more")
	}
	if cells != math.MaxInt64 {
		limits.cells = newCellBudget(cells, cellsByDefault)
	}
	limits.outputBytes = settings.defaultOutput
	if settings.hasEncoding {
		encoding, found := lookupTextEncoding(settings.encoding)
		if !found {
			return limits, errors.New("xlsx: Encoding must be one of: " + strings.Join(textEncodingNames[:], ", "))
		}
		limits.encoding = encoding
	}
	return limits, nil
}

func (l openLimits) checkSourceSize(size int64) error {
	if l.hasMaxSource && size > l.maxSource {
		return l.sourceExceeded()
	}
	return nil
}

func (l openLimits) sourceReadLimit() int64 {
	if l.maxSource == math.MaxInt64 {
		return math.MaxInt64
	}
	return l.maxSource + 1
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

type textUnit uint8

const (
	unitBytes textUnit = iota
	unitUTF16
)

type textBudget struct {
	limit     int64
	remaining atomic.Int64
	unit      textUnit
	byDefault bool
}

func newTextBudget(limit int64, unit textUnit, byDefault bool) *textBudget {
	budget := &textBudget{limit: limit, unit: unit, byDefault: byDefault}
	budget.remaining.Store(limit)
	return budget
}

func (b *textBudget) exceeded() error {
	if b.unit == unitUTF16 {
		return readError(CodeLimit, fmt.Sprintf("The workbook gave more than %d characters of cell text. This is the MaxTextChars limit.", b.limit))
	}
	return readError(CodeLimit, fmt.Sprintf("The workbook gave more than %d bytes of cell text. %s", b.limit, limitReason("MaxTextBytes", "WithMaxTextBytes", b.byDefault)))
}

func (b *textBudget) spend(text string) error {
	if b == nil {
		return nil
	}
	count := int64(len(text))
	if b.unit == unitUTF16 {
		count = int64(utf16Length(text))
	}
	return b.spendCount(count)
}

func (b *textBudget) spendCount(count int64) error {
	if b == nil {
		return nil
	}
	if b.remaining.Add(-count) < 0 {
		return b.exceeded()
	}
	return nil
}

type cellBudget struct {
	limit     int64
	remaining atomic.Int64
	byDefault bool
}

func newCellBudget(limit int64, byDefault bool) *cellBudget {
	budget := &cellBudget{limit: limit, byDefault: byDefault}
	budget.remaining.Store(limit)
	return budget
}

func (b *cellBudget) spend(count int) bool {
	return b.remaining.Add(-int64(count)) >= 0
}

func (b *cellBudget) exceeded() error {
	return readError(CodeLimit, fmt.Sprintf("The workbook gave more than %d cell slots. %s", b.limit, limitReason("MaxCells", "WithMaxCells", b.byDefault)))
}
