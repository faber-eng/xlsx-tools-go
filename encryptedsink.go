package xlsx

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

const (
	maxSealedPackageBytes = 2097152000
	sealedSpoolPattern    = "xlsx-tools-encrypt-*"
	sealedSpoolName       = "package"
	sealedBufferBytes     = 64 * 1024
	sealedSizeBytes       = 8
)

type packageSeal struct {
	keys   *writeKeys
	files  *spoolCipher
	random io.Reader
}

type encryptedSink struct {
	output  io.Writer
	files   *spoolCipher
	limit   int64
	stopped atomic.Bool

	mu        sync.Mutex
	keys      *writeKeys
	random    io.Reader
	directory string
	spool     *os.File
	plain     []byte
	filled    int
	size      int64
	spooled   int64
	failure   error
	leftover  error
}

func newPackageSeal(password string, random io.Reader) (*packageSeal, error) {
	if random == nil {
		random = rand.Reader
	}
	files, err := newSpoolCipher(random)
	if err != nil {
		return nil, err
	}
	keys, err := newWriteKeys(random, password)
	if err != nil {
		return nil, err
	}
	return &packageSeal{keys: keys, files: files, random: random}, nil
}

func (s *packageSeal) newSink(tempDir string, limit int64) (*encryptedSink, error) {
	if limit <= 0 {
		limit = maxSealedPackageBytes
	}
	directory, err := os.MkdirTemp(tempDir, sealedSpoolPattern)
	if err != nil {
		return nil, fmt.Errorf("xlsx: cannot make the temporary folder of the encrypted file: %w", err)
	}
	spool, err := os.OpenFile(filepath.Join(directory, sealedSpoolName), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("xlsx: cannot open the temporary file of the encrypted file: %w", err), os.RemoveAll(directory))
	}
	return &encryptedSink{files: s.files, limit: limit, keys: s.keys, random: s.random, directory: directory, spool: spool, plain: make([]byte, sealedBufferBytes)}, nil
}

func sinkFor(options Options) (*encryptedSink, error) {
	if options.Password == "" {
		return nil, nil
	}
	seal, err := newPackageSeal(options.Password, options.random)
	if err != nil {
		return nil, err
	}
	return seal.newSink(options.TempDir, options.maxSealedBytes)
}

func (s *encryptedSink) wrap(output io.Writer) io.Writer {
	if s == nil {
		return output
	}
	s.output = output
	return s
}

func (s *encryptedSink) release() {
	s.mu.Unlock()
	if s.stopped.Load() && s.mu.TryLock() {
		s.disposeLocked()
		s.mu.Unlock()
	}
}

func (s *encryptedSink) usableLocked() error {
	if s.failure != nil {
		return s.failure
	}
	if s.stopped.Load() || s.spool == nil {
		return errWriterClosed
	}
	return nil
}

func (s *encryptedSink) Write(chunk []byte) (int, error) {
	s.mu.Lock()
	defer s.release()
	if err := s.usableLocked(); err != nil {
		return 0, err
	}
	if int64(len(chunk)) > s.limit-s.size {
		s.failure = newWorkbookLimitError(fmt.Sprintf("The .xlsx package would be more than %d bytes. A file with a password cannot be bigger. Write fewer rows or use more files.", s.limit))
		return 0, s.failure
	}
	s.size += int64(len(chunk))
	written := len(chunk)
	for len(chunk) > 0 {
		count := copy(s.plain[s.filled:], chunk)
		s.filled += count
		chunk = chunk[count:]
		if s.filled < len(s.plain) {
			continue
		}
		if err := s.spoolBuffer(); err != nil {
			return 0, err
		}
	}
	return written, nil
}

func (s *encryptedSink) spoolBuffer() error {
	length := (s.filled + aes.BlockSize - 1) / aes.BlockSize * aes.BlockSize
	clear(s.plain[s.filled:length])
	first := uint32(s.spooled / officeSegmentBytes)
	for at := 0; at < length; at += officeSegmentBytes {
		segment := s.plain[at:min(at+officeSegmentBytes, length)]
		iv := segmentIV(officeSHA512, s.keys.keySalt, first+uint32(at/officeSegmentBytes))
		cipher.NewCBCEncrypter(s.keys.block, iv).CryptBlocks(segment, segment)
	}
	if _, err := s.spool.WriteAt(s.plain[:length], s.spooled); err != nil {
		s.failure = fmt.Errorf("xlsx: cannot write the temporary file of the encrypted file: %w", err)
		return s.failure
	}
	s.spooled += int64(length)
	s.filled = 0
	return nil
}

func (s *encryptedSink) seal(check func() error) error {
	s.mu.Lock()
	defer s.release()
	err := s.sealLocked(check)
	if err == nil && s.stopped.Load() {
		err = errWriterClosed
	}
	if err != nil && s.failure == nil {
		s.failure = err
	}
	return errors.Join(err, s.disposeLocked())
}

func (s *encryptedSink) sealLocked(check func() error) error {
	if err := s.usableLocked(); err != nil {
		return err
	}
	if s.filled > 0 {
		if err := s.spoolBuffer(); err != nil {
			return err
		}
	}
	hmacKey, err := randomBytes(s.random, writeHMACBytes)
	if err != nil {
		return err
	}
	defer clear(hmacKey)
	mac := hmac.New(sha512.New, hmacKey)
	hmacValue := make([]byte, writeHMACBytes)
	info := func() []byte { return s.keys.encryptionInfo(hmacKey, hmacValue) }
	encrypted := compoundNode{name: "EncryptedPackage", size: sealedSizeBytes + int(s.spooled), content: func(write compoundWrite) error {
		return s.copyPackage(mac, hmacValue, write)
	}}
	infoNode := compoundNode{name: "EncryptionInfo", size: len(info()), content: func(write compoundWrite) error { return write(info()) }}
	return writeCompoundFile([]compoundNode{dataSpaces(), encrypted, infoNode}, func(chunk []byte) error {
		if s.stopped.Load() {
			return errWriterClosed
		}
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		written, err := s.output.Write(chunk)
		if err == nil && written != len(chunk) {
			return io.ErrShortWrite
		}
		return err
	})
}

func (s *encryptedSink) copyPackage(mac hash.Hash, hmacValue []byte, write compoundWrite) error {
	size := binary.LittleEndian.AppendUint64(nil, uint64(s.size))
	mac.Write(size)
	if err := write(size); err != nil {
		return err
	}
	for position := int64(0); position < s.spooled; position += sealedBufferBytes {
		block := s.plain[:min(sealedBufferBytes, s.spooled-position)]
		if _, err := s.spool.ReadAt(block, position); err != nil {
			return fmt.Errorf("xlsx: cannot read the temporary file of the encrypted file: %w", err)
		}
		mac.Write(block)
		if err := write(block); err != nil {
			return err
		}
	}
	mac.Sum(hmacValue[:0])
	return nil
}

func (s *encryptedSink) disposeLocked() error {
	clear(s.plain)
	s.keys = nil
	var closeErr, removeErr error
	if s.spool != nil {
		closeErr = s.spool.Close()
		s.spool = nil
	}
	if s.directory != "" {
		if removeErr = os.RemoveAll(s.directory); removeErr == nil {
			s.directory = ""
		}
	}
	if failure := errors.Join(closeErr, removeErr); failure != nil {
		s.leftover = failure
	}
	return s.leftover
}

func (s *encryptedSink) dispose() error {
	if s == nil {
		return nil
	}
	s.stopped.Store(true)
	if !s.mu.TryLock() {
		return nil
	}
	defer s.mu.Unlock()
	return s.disposeLocked()
}

func (s *encryptedSink) CloseWithError(cause error) error {
	s.stopped.Store(true)
	var closeErr error
	if closer, closable := s.output.(errorCloser); closable {
		closeErr = closer.CloseWithError(cause)
	}
	if !s.mu.TryLock() {
		return closeErr
	}
	defer s.mu.Unlock()
	return errors.Join(closeErr, s.disposeLocked())
}
