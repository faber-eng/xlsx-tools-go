package xlsx

import (
	"crypto/aes"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const (
	encryptedBlockBytes = 65536
	encryptedHashBytes  = 16
	encryptedSlots      = 4
)

type encryptedSlot struct {
	mutex   sync.Mutex
	index   int64
	checked bool
	data    []byte
	plain   [officeSegmentBytes]byte
}

type encryptedSource struct {
	stream  *streamBytes
	key     *packageKey
	table   []byte
	size    int64
	closed  *atomic.Bool
	ended   atomic.Bool
	failure atomic.Pointer[ReadError]
	slots   [encryptedSlots]encryptedSlot
}

func blockHash(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:encryptedHashBytes]
}

func openEncryptedSource(file *compoundFile, password string) (*encryptedSource, error) {
	streams := file.encryption
	if streams.info.size > maxEncryptionInfoBytes {
		return nil, encryptionInfoTooLarge()
	}
	info, err := file.readWholeStream(streams.info)
	if err != nil {
		return nil, err
	}
	parsed, err := parseEncryptionInfo(info)
	if err != nil {
		return nil, err
	}
	key, err := unlockPackage(parsed, password)
	if err != nil {
		return nil, err
	}
	defer key.clearIntegrity()
	stream, err := file.streamBytes(streams.encryptedPackage)
	if err != nil {
		return nil, err
	}
	file.releaseTables()
	if stream.size < packageSizeBytes {
		return nil, damagedEncryption()
	}
	start := make([]byte, packageSizeBytes)
	if err := readPackage(stream, start, 0); err != nil {
		return nil, err
	}
	source := &encryptedSource{stream: stream, key: key, closed: file.closed}
	if key.chained {
		if source.table, err = checkEncryptedPackage(key, stream, start); err != nil {
			return nil, err
		}
	}
	if source.size, err = packagePlainSize(start, stream.size); err != nil {
		return nil, err
	}
	return source, nil
}

func readPackage(stream *streamBytes, target []byte, offset int64) error {
	err := stream.readInto(target, offset)
	if errors.Is(err, errStreamShort) {
		return damagedEncryption()
	}
	return err
}

func checkEncryptedPackage(key *packageKey, stream *streamBytes, start []byte) ([]byte, error) {
	mac := hmac.New(key.hash.new, key.hmacKey)
	mac.Write(start)
	body := stream.size - packageSizeBytes
	blocks := (body + encryptedBlockBytes - 1) / encryptedBlockBytes
	table := make([]byte, blocks*encryptedHashBytes)
	buffer := make([]byte, min(body, encryptedBlockBytes))
	for index := int64(0); index < blocks; index++ {
		data := buffer[:min(encryptedBlockBytes, body-index*encryptedBlockBytes)]
		if err := readPackage(stream, data, packageSizeBytes+index*encryptedBlockBytes); err != nil {
			return nil, err
		}
		mac.Write(data)
		copy(table[index*encryptedHashBytes:], blockHash(data))
	}
	if !hmac.Equal(mac.Sum(nil), key.hmacValue) {
		return nil, damagedEncryption()
	}
	return table, nil
}

func (s *encryptedSource) usable() error {
	if s.ended.Load() || s.closed != nil && s.closed.Load() {
		return closedError()
	}
	if failure := s.failure.Load(); failure != nil {
		return failure
	}
	return nil
}

func (s *encryptedSource) fail(err error) error {
	if stopped := s.usable(); stopped != nil {
		return stopped
	}
	var failure *ReadError
	if !errors.As(err, &failure) {
		failure = readErrorCause(CodeIO, "Cannot read the encrypted file: "+err.Error(), err)
	}
	s.failure.CompareAndSwap(nil, failure)
	return failure
}

func (s *encryptedSource) ReadAt(target []byte, offset int64) (int, error) {
	if err := s.usable(); err != nil {
		return 0, err
	}
	if offset < 0 {
		return 0, fmt.Errorf("xlsx: negative offset %d", offset)
	}
	wanted := len(target)
	target = target[:min(int64(wanted), max(s.size-offset, 0))]
	for done := 0; done < len(target); {
		count, err := s.readBlock(target[done:], offset+int64(done))
		if err != nil {
			return done, err
		}
		done += count
	}
	if len(target) < wanted {
		return len(target), io.EOF
	}
	return wanted, nil
}

func (s *encryptedSource) readBlock(target []byte, offset int64) (int, error) {
	index := offset / encryptedBlockBytes
	blockStart := index * encryptedBlockBytes
	begin := int(offset - blockStart)
	end := min(encryptedBlockBytes, begin+len(target))
	to := (end + aes.BlockSize - 1) / aes.BlockSize * aes.BlockSize

	slot := &s.slots[index%encryptedSlots]
	slot.mutex.Lock()
	defer slot.mutex.Unlock()
	if err := s.usable(); err != nil {
		return 0, err
	}
	if err := s.load(slot, index, begin-begin%aes.BlockSize, to); err != nil {
		return 0, s.fail(err)
	}
	step := aes.BlockSize
	if s.key.chained {
		step = officeSegmentBytes
	}
	for segment := begin - begin%step; segment < end; segment += step {
		length := min(step, to-segment)
		cipherText := slot.data[segment : segment+length]
		number := uint32((blockStart + int64(segment)) / officeSegmentBytes)
		if segment >= begin && segment+length <= end {
			s.key.decryptSegment(target[segment-begin:segment-begin+length], cipherText, number)
			continue
		}
		plain := slot.plain[:length]
		s.key.decryptSegment(plain, cipherText, number)
		from := max(begin, segment)
		copy(target[from-begin:end-begin], plain[from-segment:])
	}
	return end - begin, nil
}

func (s *encryptedSource) load(slot *encryptedSlot, index int64, from, to int) error {
	if s.table != nil && slot.checked && slot.index == index {
		return nil
	}
	if slot.data == nil {
		slot.data = make([]byte, encryptedBlockBytes)
	}
	blockStart := int64(packageSizeBytes) + index*encryptedBlockBytes
	if s.table == nil {
		return readPackage(s.stream, slot.data[from:to], blockStart+int64(from))
	}
	slot.checked = false
	data := slot.data[:min(encryptedBlockBytes, s.stream.size-blockStart)]
	if err := readPackage(s.stream, data, blockStart); err != nil {
		return err
	}
	if string(blockHash(data)) != string(s.table[index*encryptedHashBytes:(index+1)*encryptedHashBytes]) {
		return damagedEncryption()
	}
	slot.index = index
	slot.checked = true
	return nil
}

func (s *encryptedSource) close() {
	s.ended.Store(true)
	for index := range s.slots {
		slot := &s.slots[index]
		slot.mutex.Lock()
		slot.checked = false
		slot.data = nil
		clear(slot.plain[:])
		slot.mutex.Unlock()
	}
}
