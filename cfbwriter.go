package xlsx

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

const (
	compoundSectorBytes       = 512
	compoundMiniSectorBytes   = 64
	compoundMiniCutoff        = 4096
	compoundEntriesPerSector  = compoundSectorBytes / 4
	compoundHeaderDIFAT       = 109
	compoundDIFATEntries      = compoundEntriesPerSector - 1
	compoundDirectoryBytes    = 128
	compoundDirectoryInSector = compoundSectorBytes / compoundDirectoryBytes
	compoundSectorsPerWrite   = 128

	compoundDIFATSector = 0xfffffffc
	compoundFATSector   = 0xfffffffd
	compoundEndOfChain  = 0xfffffffe
	compoundFreeSector  = 0xffffffff
	compoundNoEntry     = 0xffffffff

	compoundStorageType = 1
	compoundStreamType  = 2
	compoundRootType    = 5
	compoundBlack       = 1
)

type compoundWrite func(chunk []byte) error

type compoundNode struct {
	name     string
	children []compoundNode
	size     int
	content  func(write compoundWrite) error
}

type compoundEntry struct {
	name    string
	kind    byte
	left    uint32
	right   uint32
	child   uint32
	start   uint32
	size    int
	content func(write compoundWrite) error
}

type compoundChain struct {
	first int
	count int
}

type compoundLayout struct {
	difat  int
	fat    int
	chains []compoundChain
	total  int
}

func compoundStorage(name string, children ...compoundNode) compoundNode {
	return compoundNode{name: name, children: children}
}

func compoundBytes(name string, parts ...[]byte) compoundNode {
	data := slices.Concat(parts...)
	return compoundNode{name: name, size: len(data), content: func(write compoundWrite) error { return write(data) }}
}

func newCompoundEntry(name string, kind byte) compoundEntry {
	return compoundEntry{name: name, kind: kind, left: compoundNoEntry, right: compoundNoEntry, child: compoundNoEntry}
}

func compareCompoundNames(first, second string) int {
	if difference := utf16Length(first) - utf16Length(second); difference != 0 {
		return difference
	}
	return strings.Compare(strings.ToUpper(first), strings.ToUpper(second))
}

func linkSiblings(entries []compoundEntry, sorted []int) uint32 {
	if len(sorted) == 0 {
		return compoundNoEntry
	}
	middle := len(sorted) / 2
	entry := &entries[sorted[middle]]
	entry.left = linkSiblings(entries, sorted[:middle])
	entry.right = linkSiblings(entries, sorted[middle+1:])
	return uint32(sorted[middle])
}

func addCompoundChildren(entries []compoundEntry, parent int, children []compoundNode) []compoundEntry {
	added := make([]int, 0, len(children))
	for _, node := range children {
		added = append(added, len(entries))
		entry := newCompoundEntry(node.name, compoundStorageType)
		if node.content != nil {
			entry.kind, entry.size, entry.content = compoundStreamType, node.size, node.content
		}
		entries = append(entries, entry)
	}
	for index, node := range children {
		if node.content == nil {
			entries = addCompoundChildren(entries, added[index], node.children)
		}
	}
	slices.SortFunc(added, func(first, second int) int { return compareCompoundNames(entries[first].name, entries[second].name) })
	entries[parent].child = linkSiblings(entries, added)
	return entries
}

func compoundSectors(length, sector int) int {
	return length/sector + min(length%sector, 1)
}

func layOutCompound(chainSectors []int) compoundLayout {
	content := 0
	for _, count := range chainSectors {
		content += count
	}
	var layout compoundLayout
	for {
		fat := compoundSectors(content+layout.fat+layout.difat, compoundEntriesPerSector)
		difat := 0
		if fat > compoundHeaderDIFAT {
			difat = compoundSectors(fat-compoundHeaderDIFAT, compoundDIFATEntries)
		}
		if fat == layout.fat && difat == layout.difat {
			break
		}
		layout.fat, layout.difat = fat, difat
	}
	next := layout.difat + layout.fat
	for _, count := range chainSectors {
		layout.chains = append(layout.chains, compoundChain{first: next, count: count})
		next += count
	}
	layout.total = next
	return layout
}

func (l *compoundLayout) fatEntry(sector int) uint32 {
	switch {
	case sector < l.difat:
		return compoundDIFATSector
	case sector < l.difat+l.fat:
		return compoundFATSector
	case sector >= l.total:
		return compoundFreeSector
	}
	for _, chain := range l.chains {
		if sector >= chain.first+chain.count {
			continue
		}
		if sector == chain.first+chain.count-1 {
			return compoundEndOfChain
		}
		return uint32(sector + 1)
	}
	return compoundFreeSector
}

func (c compoundChain) start() uint32 {
	if c.count == 0 {
		return compoundEndOfChain
	}
	return uint32(c.first)
}

func (l *compoundLayout) header(directory, miniFAT compoundChain) []byte {
	header := make([]byte, compoundSectorBytes)
	little := binary.LittleEndian
	copy(header, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	little.PutUint16(header[24:], 0x3e)
	little.PutUint16(header[26:], 3)
	little.PutUint16(header[28:], 0xfffe)
	little.PutUint16(header[30:], 9)
	little.PutUint16(header[32:], 6)
	little.PutUint32(header[44:], uint32(l.fat))
	little.PutUint32(header[48:], directory.start())
	little.PutUint32(header[56:], compoundMiniCutoff)
	little.PutUint32(header[60:], miniFAT.start())
	little.PutUint32(header[64:], uint32(miniFAT.count))
	firstDIFAT := uint32(compoundEndOfChain)
	if l.difat > 0 {
		firstDIFAT = 0
	}
	little.PutUint32(header[68:], firstDIFAT)
	little.PutUint32(header[72:], uint32(l.difat))
	for index := range compoundHeaderDIFAT {
		sector := uint32(compoundFreeSector)
		if index < l.fat {
			sector = uint32(l.difat + index)
		}
		little.PutUint32(header[76+index*4:], sector)
	}
	return header
}

func writeCompoundSectors(count int, fill func(sector []byte, index int), write compoundWrite) error {
	for first := 0; first < count; first += compoundSectorsPerWrite {
		sectors := min(compoundSectorsPerWrite, count-first)
		block := make([]byte, sectors*compoundSectorBytes)
		for index := range sectors {
			fill(block[index*compoundSectorBytes:(index+1)*compoundSectorBytes], first+index)
		}
		if err := write(block); err != nil {
			return err
		}
	}
	return nil
}

func (l *compoundLayout) writeDIFAT(write compoundWrite) error {
	return writeCompoundSectors(l.difat, func(sector []byte, index int) {
		for position := range compoundDIFATEntries {
			fatIndex := compoundHeaderDIFAT + index*compoundDIFATEntries + position
			value := uint32(compoundFreeSector)
			if fatIndex < l.fat {
				value = uint32(l.difat + fatIndex)
			}
			binary.LittleEndian.PutUint32(sector[position*4:], value)
		}
		next := uint32(compoundEndOfChain)
		if index < l.difat-1 {
			next = uint32(index + 1)
		}
		binary.LittleEndian.PutUint32(sector[compoundDIFATEntries*4:], next)
	}, write)
}

func (l *compoundLayout) writeFAT(write compoundWrite) error {
	return writeCompoundSectors(l.fat, func(sector []byte, index int) {
		for position := range compoundEntriesPerSector {
			binary.LittleEndian.PutUint32(sector[position*4:], l.fatEntry(index*compoundEntriesPerSector+position))
		}
	}, write)
}

func writeCompoundStream(entry compoundEntry, write compoundWrite) error {
	written := 0
	err := entry.content(func(chunk []byte) error {
		written += len(chunk)
		if written > entry.size {
			return fmt.Errorf("xlsx: the stream %q of the compound file has more than %d bytes", entry.name, entry.size)
		}
		return write(chunk)
	})
	if err != nil {
		return err
	}
	if written != entry.size {
		return fmt.Errorf("xlsx: the stream %q of the compound file has %d bytes, not %d", entry.name, written, entry.size)
	}
	return nil
}

func writeDirectoryEntry(target []byte, entry compoundEntry) {
	little := binary.LittleEndian
	little.PutUint32(target[68:], entry.left)
	little.PutUint32(target[72:], entry.right)
	little.PutUint32(target[76:], entry.child)
	if entry.kind == 0 {
		return
	}
	units := utf16.Encode([]rune(entry.name))
	for index, unit := range units {
		little.PutUint16(target[index*2:], unit)
	}
	little.PutUint16(target[64:], uint16((len(units)+1)*2))
	target[66] = entry.kind
	target[67] = compoundBlack
	little.PutUint32(target[116:], entry.start)
	little.PutUint32(target[120:], uint32(entry.size))
}

func writeCompoundFile(children []compoundNode, write compoundWrite) error {
	entries := addCompoundChildren([]compoundEntry{newCompoundEntry("Root Entry", compoundRootType)}, 0, children)

	var large, small []int
	var miniNext []uint32
	for index := range entries {
		entry := &entries[index]
		if entry.content == nil {
			continue
		}
		if entry.size >= compoundMiniCutoff {
			large = append(large, index)
			continue
		}
		small = append(small, index)
		count := compoundSectors(entry.size, compoundMiniSectorBytes)
		entry.start = compoundEndOfChain
		if count > 0 {
			entry.start = uint32(len(miniNext))
		}
		for sector := 1; sector <= count; sector++ {
			next := uint32(compoundEndOfChain)
			if sector < count {
				next = uint32(len(miniNext) + 1)
			}
			miniNext = append(miniNext, next)
		}
	}

	chainSectors := make([]int, 0, len(large)+3)
	for _, index := range large {
		chainSectors = append(chainSectors, compoundSectors(entries[index].size, compoundSectorBytes))
	}
	miniStreamSectors := compoundSectors(len(miniNext)*compoundMiniSectorBytes, compoundSectorBytes)
	chainSectors = append(chainSectors, compoundSectors(len(entries), compoundDirectoryInSector), compoundSectors(len(miniNext), compoundEntriesPerSector), miniStreamSectors)
	layout := layOutCompound(chainSectors)
	directory, miniFAT := layout.chains[len(large)], layout.chains[len(large)+1]
	for position, index := range large {
		entries[index].start = uint32(layout.chains[position].first)
	}
	entries[0].start = layout.chains[len(large)+2].start()
	entries[0].size = len(miniNext) * compoundMiniSectorBytes

	if err := write(layout.header(directory, miniFAT)); err != nil {
		return err
	}
	if err := layout.writeDIFAT(write); err != nil {
		return err
	}
	if err := layout.writeFAT(write); err != nil {
		return err
	}
	for _, index := range large {
		if err := writeCompoundStream(entries[index], write); err != nil {
			return err
		}
		if rest := entries[index].size % compoundSectorBytes; rest > 0 {
			if err := write(make([]byte, compoundSectorBytes-rest)); err != nil {
				return err
			}
		}
	}

	err := writeCompoundSectors(directory.count, func(sector []byte, index int) {
		for position := range compoundDirectoryInSector {
			entry := newCompoundEntry("", 0)
			if number := index*compoundDirectoryInSector + position; number < len(entries) {
				entry = entries[number]
			}
			writeDirectoryEntry(sector[position*compoundDirectoryBytes:(position+1)*compoundDirectoryBytes], entry)
		}
	}, write)
	if err != nil {
		return err
	}
	err = writeCompoundSectors(miniFAT.count, func(sector []byte, index int) {
		for position := range compoundEntriesPerSector {
			value := uint32(compoundFreeSector)
			if number := index*compoundEntriesPerSector + position; number < len(miniNext) {
				value = miniNext[number]
			}
			binary.LittleEndian.PutUint32(sector[position*4:], value)
		}
	}, write)
	if err != nil {
		return err
	}

	mini := make([]byte, miniStreamSectors*compoundSectorBytes)
	at := 0
	for _, index := range small {
		if entries[index].size > 0 {
			at = int(entries[index].start) * compoundMiniSectorBytes
		}
		err := writeCompoundStream(entries[index], func(chunk []byte) error {
			at += copy(mini[at:], chunk)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if len(mini) == 0 {
		return nil
	}
	return write(mini)
}
