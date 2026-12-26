package xlsx

import (
	"fmt"
	"unicode/utf8"
)

const (
	defaultMaxSharedStringBytes = 268435456
	sharedChunkBytes            = 65536
	sharedIndexBytesPerString   = 6
	maxSharedTotalBytes         = 0xfffffff0
	sharedPageShift             = 14
	sharedPageEntries           = 1 << sharedPageShift
	sharedPageMask              = sharedPageEntries - 1
)

type sharedStringTable struct {
	maxBytes   int64
	chunks     []string
	chunkBase  []uint32
	part       []byte
	totalBytes uint64
	ends       [][]uint32
	chunkOf    [][]uint16
	count      int
}

func newSharedStringTable(maxBytes int64) *sharedStringTable {
	return &sharedStringTable{maxBytes: maxBytes}
}

func (t *sharedStringTable) bytes() int64 {
	return int64(t.totalBytes) + int64(t.count)*sharedIndexBytesPerString
}

func (t *sharedStringTable) add(text []byte) error {
	nextTotal := t.totalBytes + uint64(len(text))
	nextBytes := int64(nextTotal) + int64(t.count+1)*sharedIndexBytesPerString
	if nextBytes > t.maxBytes || nextTotal > maxSharedTotalBytes {
		return readError(CodeLimit, fmt.Sprintf("The shared string table is larger than %d bytes. Set the MaxSharedStringBytes option to a higher value.", t.maxBytes))
	}
	if len(t.part) > 0 && len(t.part)+len(text) > sharedChunkBytes {
		t.sealChunk()
	}
	if len(t.part) == 0 {
		t.chunkBase = append(t.chunkBase[:len(t.chunks)], uint32(t.totalBytes))
	}
	slot := t.count & sharedPageMask
	if slot == 0 {
		t.ends = append(t.ends, make([]uint32, sharedPageEntries))
		t.chunkOf = append(t.chunkOf, make([]uint16, sharedPageEntries))
	}
	page := t.count >> sharedPageShift
	t.chunkOf[page][slot] = uint16(len(t.chunks))
	t.part = append(t.part, text...)
	t.totalBytes = nextTotal
	t.ends[page][slot] = uint32(nextTotal)
	t.count++
	if len(t.part) >= sharedChunkBytes {
		t.sealChunk()
	}
	return nil
}

func (t *sharedStringTable) finish() {
	if len(t.part) > 0 {
		t.sealChunk()
	}
	t.part = nil
}

func (t *sharedStringTable) sealChunk() {
	t.chunks = append(t.chunks, string(t.part))
	t.part = t.part[:0]
}

func (t *sharedStringTable) get(index int) (string, bool) {
	if index < 0 || index >= t.count {
		return "", false
	}
	page, slot := index>>sharedPageShift, index&sharedPageMask
	number := int(t.chunkOf[page][slot])
	if number >= len(t.chunks) {
		return "", true
	}
	start := uint32(0)
	if index > 0 {
		start = t.ends[(index-1)>>sharedPageShift][(index-1)&sharedPageMask]
	}
	base := t.chunkBase[number]
	return t.chunks[number][start-base : t.ends[page][slot]-base], true
}

type sharedStringsHandler struct {
	table         *sharedStringTable
	wantText      bool
	phoneticDepth int
	current       []byte
	runStart      int
	decoded       []byte
}

func appendDecodedRun(text []byte, runStart int, scratch []byte) ([]byte, []byte) {
	if !hasEscapes(text[runStart:]) {
		return text, scratch
	}
	scratch = appendDecodedEscapes(scratch[:0], text[runStart:])
	return append(text[:runStart], scratch...), scratch
}

func (h *sharedStringsHandler) wantsText() bool {
	return h.wantText
}

func (h *sharedStringsHandler) open(name []byte, _ *xmlAttributes) error {
	switch string(name) {
	case "t":
		if h.phoneticDepth == 0 {
			h.endRun()
			h.wantText = true
		}
	case "rPh":
		h.phoneticDepth++
	case "si":
		h.current = h.current[:0]
		h.runStart = 0
	}
	return nil
}

func (h *sharedStringsHandler) endRun() {
	h.current, h.decoded = appendDecodedRun(h.current, h.runStart, h.decoded)
	h.runStart = len(h.current)
}

func (h *sharedStringsHandler) text(text []byte) error {
	h.current = append(h.current, text...)
	if len(h.current) > maxXMLTokenBytes {
		return readError(CodeLimit, fmt.Sprintf("A shared string is longer than %d bytes", maxXMLTokenBytes))
	}
	return nil
}

func (h *sharedStringsHandler) close(name []byte) error {
	switch string(name) {
	case "t":
		h.wantText = false
	case "rPh":
		h.phoneticDepth--
	case "si":
		h.endRun()
		text := h.current
		if !utf8.Valid(text) {
			text = []byte(validUTF8String(text))
		}
		h.current = h.current[:0]
		h.runStart = 0
		return h.table.add(text)
	}
	return nil
}
