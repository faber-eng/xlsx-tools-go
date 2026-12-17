package xlsx

import (
	"compress/flate"
	"errors"
	"io"
	"strings"
	"sync"
)

const (
	maxInflatedTableBytes = 8 << 20
	maxTableEntries       = 1 << 21
)

func damagedTableError() error {
	return errors.New("The encoding table is damaged.")
}

type rangeTable struct {
	pointers   []uint32
	codePoints []uint32
}

func inflateTable(deflated string) ([]byte, error) {
	reader := flate.NewReader(strings.NewReader(deflated))
	defer reader.Close()
	inflated, err := io.ReadAll(io.LimitReader(reader, maxInflatedTableBytes))
	if err != nil {
		return nil, damagedTableError()
	}
	return inflated, nil
}

func readVarint(data []byte, at *int) (uint64, error) {
	var value uint64
	var scale uint64 = 1
	for *at < len(data) {
		current := data[*at]
		*at++
		value += uint64(current&0x7f) * scale
		if current < 0x80 {
			return value, nil
		}
		scale *= 128
		if scale > 1<<56 {
			break
		}
	}
	return 0, damagedTableError()
}

func unzigzag(value uint64) int64 {
	if value%2 == 0 {
		return int64(value / 2)
	}
	return -int64((value + 1) / 2)
}

func readIndex(deflated string) ([]uint32, error) {
	data, err := inflateTable(deflated)
	if err != nil {
		return nil, err
	}
	at := 0
	size, err := readVarint(data, &at)
	if err != nil || size > maxTableEntries {
		return nil, damagedTableError()
	}
	table := make([]uint32, size)
	var previous int64
	for pointer := range table {
		token, err := readVarint(data, &at)
		if err != nil {
			return nil, err
		}
		if token == 0 {
			continue
		}
		previous += unzigzag(token - 1)
		if previous < 0 || previous > 0x10ffff {
			return nil, damagedTableError()
		}
		table[pointer] = uint32(previous)
	}
	return table, nil
}

func readRanges(deflated string) (*rangeTable, error) {
	data, err := inflateTable(deflated)
	if err != nil {
		return nil, err
	}
	at := 0
	count, err := readVarint(data, &at)
	if err != nil || count > maxTableEntries {
		return nil, damagedTableError()
	}
	table := &rangeTable{pointers: make([]uint32, count), codePoints: make([]uint32, count)}
	var pointer, codePoint int64
	for index := range table.pointers {
		step, err := readVarint(data, &at)
		if err != nil {
			return nil, err
		}
		delta, err := readVarint(data, &at)
		if err != nil {
			return nil, err
		}
		pointer += int64(step)
		codePoint += unzigzag(delta)
		if pointer < 0 || pointer > 0xffffffff || codePoint < 0 || codePoint > 0x10ffff {
			return nil, damagedTableError()
		}
		table.pointers[index] = uint32(pointer)
		table.codePoints[index] = uint32(codePoint)
	}
	if count == 0 {
		return nil, damagedTableError()
	}
	return table, nil
}

func readSingleByteIndex(deflated string) (*[128]uint32, error) {
	index, err := readIndex(deflated)
	if err != nil {
		return nil, err
	}
	if len(index) != 128 {
		return nil, damagedTableError()
	}
	var table [128]uint32
	for position, codePoint := range index {
		if codePoint == 0 {
			codePoint = 0xfffd
		}
		table[position] = codePoint
	}
	return &table, nil
}

var (
	loadJIS0208       = sync.OnceValues(func() ([]uint32, error) { return readIndex(deflatedJIS0208) })
	loadJIS0212       = sync.OnceValues(func() ([]uint32, error) { return readIndex(deflatedJIS0212) })
	loadGB18030       = sync.OnceValues(func() ([]uint32, error) { return readIndex(deflatedGB18030) })
	loadGB18030Ranges = sync.OnceValues(func() (*rangeTable, error) { return readRanges(deflatedGB18030Ranges) })
	loadBig5          = sync.OnceValues(func() ([]uint32, error) { return readIndex(deflatedBig5) })
	loadEUCKR         = sync.OnceValues(func() ([]uint32, error) { return readIndex(deflatedEUCKR) })
)

func singleByteTable(encoding string) (*[128]uint32, error) {
	if encoding == "iso-8859-8-i" {
		encoding = "iso-8859-8"
	}
	loader, found := singleByteLoaders[encoding]
	if !found {
		return nil, errors.New("Not a single-byte encoding: " + encoding)
	}
	return loader()
}
