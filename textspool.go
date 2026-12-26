package xlsx

import (
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const spoolBufferLength = 64 * 1024

type textSpool struct {
	workDirectory func() (string, error)
	assertActive  func() error
	name          string
	content       string
	pending       []byte
	file          *os.File
	path          string
	cipher        *spoolCipher
	cipherStart   spoolStart
	encryption    cipher.Stream
}

func (s *textSpool) flushWhenFull() error {
	if len(s.pending) >= spoolBufferLength {
		return s.flush()
	}
	return nil
}

func (s *textSpool) flush() error {
	if len(s.pending) == 0 {
		return nil
	}
	if s.file == nil {
		directory, err := s.workDirectory()
		if err != nil {
			return err
		}
		path := filepath.Join(directory, s.name)
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("xlsx: cannot open the temporary file of the %s: %w", s.content, err)
		}
		s.file = file
		s.path = path
		if err := s.startEncryption(); err != nil {
			return err
		}
	}
	if err := s.assertActive(); err != nil {
		return err
	}
	if s.encryption != nil {
		s.encryption.XORKeyStream(s.pending, s.pending)
	}
	if _, err := s.file.Write(s.pending); err != nil {
		return err
	}
	s.pending = s.pending[:0]
	return nil
}

func (s *textSpool) startEncryption() error {
	if s.cipher == nil {
		return nil
	}
	start, err := s.cipher.newStart()
	if err != nil {
		return err
	}
	s.cipherStart = start
	s.encryption = s.cipher.streamAt(start, 0)
	return nil
}

func (s *textSpool) writeTo(output io.Writer, header, footer string) error {
	if s.file == nil {
		if _, err := io.WriteString(output, header); err != nil {
			return err
		}
		if _, err := output.Write(s.pending); err != nil {
			return err
		}
		_, err := io.WriteString(output, footer)
		return err
	}
	if err := s.flush(); err != nil {
		return err
	}
	if _, err := io.WriteString(output, header); err != nil {
		return err
	}
	block := make([]byte, spoolBufferLength)
	var decryption cipher.Stream
	if s.cipher != nil {
		decryption = s.cipher.streamAt(s.cipherStart, 0)
	}
	var position int64
	for {
		read, err := s.file.ReadAt(block, position)
		if read > 0 {
			if decryption != nil {
				decryption.XORKeyStream(block[:read], block[:read])
			}
			if _, writeErr := output.Write(block[:read]); writeErr != nil {
				return writeErr
			}
			position += int64(read)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	_, err := io.WriteString(output, footer)
	return err
}

func (s *textSpool) close() error {
	var closeErr, removeErr error
	if s.file != nil {
		closeErr = s.file.Close()
		s.file = nil
	}
	if s.path != "" {
		removeErr = os.Remove(s.path)
		if errors.Is(removeErr, os.ErrNotExist) {
			removeErr = nil
		}
		s.path = ""
	}
	s.pending = nil
	return errors.Join(closeErr, removeErr)
}
