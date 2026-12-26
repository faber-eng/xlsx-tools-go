package xlsx

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
)

var errStreamShort = errors.New("xlsx: the file ends inside a stream")

type encryptionStreams struct {
	info             cfbStream
	encryptedPackage cfbStream
}

type streamBytes struct {
	file    *compoundFile
	size    int64
	mini    []byte
	indexes []uint32
	sectors []uint32
	list    []uint32
}

func (s *streamBytes) readFile(target []byte, position int64) error {
	if s.file.closed != nil && s.file.closed.Load() {
		return closedError()
	}
	count, err := s.file.source.ReadAt(target, position)
	switch {
	case count == len(target):
		return nil
	case err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return errStreamShort
	}
	return readErrorCause(CodeIO, "Cannot read the file: "+err.Error(), err)
}

func (s *streamBytes) readInto(target []byte, offset int64) error {
	if offset < 0 || offset+int64(len(target)) > s.size {
		return errStreamShort
	}
	if s.mini != nil {
		copy(target, s.mini[offset:])
		return nil
	}
	sectorSize := int64(s.file.sectorSize)
	for filled := 0; filled < len(target); {
		at := offset + int64(filled)
		first, available := s.run(at)
		take := int(min(int64(len(target)-filled), available))
		position := (int64(first)+1)*sectorSize + at%sectorSize
		if err := s.readFile(target[filled:filled+take], position); err != nil {
			return err
		}
		filled += take
	}
	return nil
}

func (s *streamBytes) run(at int64) (uint32, int64) {
	sectorSize := int64(s.file.sectorSize)
	index := at / sectorSize
	intra := at - index*sectorSize
	if s.list != nil {
		last := index
		for last+1 < int64(len(s.list)) && last-index < encryptedBlockBytes/sectorSize && int64(s.list[last+1]) == int64(s.list[last])+1 {
			last++
		}
		return s.list[index], (last-index+1)*sectorSize - intra
	}
	run := sort.Search(len(s.indexes), func(candidate int) bool { return int64(s.indexes[candidate]) > index }) - 1
	end := s.size
	if run+1 < len(s.indexes) {
		end = int64(s.indexes[run+1]) * sectorSize
	}
	return s.sectors[run] + uint32(index-int64(s.indexes[run])), end - at
}

func (c *compoundFile) streamBytes(stream cfbStream) (*streamBytes, error) {
	result := &streamBytes{file: c, size: int64(stream.size)}
	if stream.mini {
		data, err := c.readMini(stream)
		if err != nil {
			return nil, err
		}
		result.mini = data
		return result, nil
	}
	count := int64((stream.size + uint64(c.sectorSize) - 1) / uint64(c.sectorSize))
	visited := newVisitedSet(c.sectorCount)
	sector := stream.startSector
	previous := int64(-2)
	for index := int64(0); index < count; index++ {
		if int64(sector) >= c.sectorCount {
			return nil, sectorError(sector)
		}
		if err := visited.mark(sector, stream.name); err != nil {
			return nil, err
		}
		switch {
		case result.list != nil:
			result.list[index] = sector
		case int64(sector) != previous+1:
			if int64(len(result.indexes)+1)*2 > count {
				result.expandRuns(count, index)
				result.list[index] = sector
			} else {
				result.indexes = append(result.indexes, uint32(index))
				result.sectors = append(result.sectors, sector)
			}
		}
		previous = int64(sector)
		following, err := c.next(sector)
		if err != nil {
			return nil, err
		}
		if index+1 < count {
			if following == cfbEndOfChain {
				return nil, shortStreamError(stream)
			}
			sector = following
		}
	}
	result.indexes = slices.Clip(result.indexes)
	result.sectors = slices.Clip(result.sectors)
	return result, nil
}

func (s *streamBytes) expandRuns(count, filled int64) {
	s.list = make([]uint32, count)
	for run := range s.indexes {
		end := filled
		if run+1 < len(s.indexes) {
			end = int64(s.indexes[run+1])
		}
		start := int64(s.indexes[run])
		for at := start; at < end; at++ {
			s.list[at] = s.sectors[run] + uint32(at-start)
		}
	}
	s.indexes, s.sectors = nil, nil
}

func (c *compoundFile) readWholeStream(stream cfbStream) ([]byte, error) {
	reader, err := c.streamBytes(stream)
	if err != nil {
		return nil, err
	}
	data := make([]byte, reader.size)
	if err := reader.readInto(data, 0); err != nil {
		if errors.Is(err, errStreamShort) {
			return nil, badXLS(fmt.Sprintf("The compound file ends inside the stream %s.", stream.name))
		}
		return nil, err
	}
	return data, nil
}

func (c *compoundFile) releaseTables() {
	c.fatTable = nil
	c.fatCache = nil
	c.fatCacheIndex = -1
}
