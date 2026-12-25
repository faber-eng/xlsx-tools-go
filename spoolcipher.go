package xlsx

import (
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"io"
)

const spoolKeyBytes = 32

type spoolStart [aes.BlockSize]byte

type spoolCipher struct {
	block  cipher.Block
	random io.Reader
}

func newSpoolCipher(random io.Reader) (*spoolCipher, error) {
	var key [spoolKeyBytes]byte
	defer clear(key[:])
	if _, err := io.ReadFull(random, key[:]); err != nil {
		return nil, fmt.Errorf("xlsx: cannot make a random key: %w", err)
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("xlsx: cannot encrypt the temporary files: %w", err)
	}
	return &spoolCipher{block: block, random: random}, nil
}

func (c *spoolCipher) newStart() (spoolStart, error) {
	var start spoolStart
	if _, err := io.ReadFull(c.random, start[:]); err != nil {
		return start, fmt.Errorf("xlsx: cannot make a random start value: %w", err)
	}
	return start, nil
}

func (c *spoolCipher) streamAt(start spoolStart, offset int64) cipher.Stream {
	carry := uint64(offset / aes.BlockSize)
	for index := len(start) - 1; index >= 0 && carry > 0; index-- {
		sum := uint64(start[index]) + carry&0xff
		start[index] = byte(sum)
		carry = carry>>8 + sum>>8
	}
	stream := cipher.NewCTR(c.block, start[:])
	var skipped [aes.BlockSize]byte
	stream.XORKeyStream(skipped[:offset%aes.BlockSize], skipped[:offset%aes.BlockSize])
	return stream
}
