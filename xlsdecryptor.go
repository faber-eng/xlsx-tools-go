package xlsx

import (
	"crypto/rc4"
	"encoding/binary"
)

const (
	xlsKeyBlockBytes      = 1024
	xlsPlainPositionBytes = 4

	recUsrExcl      = 0x0194
	recFileLock     = 0x0195
	recInterfaceHdr = 0x00e1
	recRRDInfo      = 0x0196
	recRRDHead      = 0x0138
)

func plainRecordBytes(id uint16, length int) int {
	switch id {
	case recBOF, recFilepass, recUsrExcl, recFileLock, recInterfaceHdr, recRRDInfo, recRRDHead:
		return length
	case recBoundsht:
		return min(xlsPlainPositionBytes, length)
	}
	return 0
}

type xlsEncryption struct {
	keys *xlsKeys
	from int64
}

type xlsDecryptor struct {
	encryption     xlsEncryption
	position       int64
	stream         *rc4.Cipher
	block          int64
	cipherPosition int64
	header         [biffHeaderBytes]byte
	headerLength   int
	bodyLeft       int
	plainLeft      int
	skipped        [xlsKeyBlockBytes]byte
}

func newXlsDecryptor(encryption xlsEncryption, position int64) *xlsDecryptor {
	return &xlsDecryptor{encryption: encryption, position: position, block: -1}
}

func (d *xlsDecryptor) decrypt(data []byte) error {
	length := len(data)
	for at := 0; at < length; {
		if d.headerLength < biffHeaderBytes {
			d.header[d.headerLength] = data[at]
			d.headerLength++
			at++
			d.position++
			if d.headerLength == biffHeaderBytes {
				d.startBody()
			}
			continue
		}
		var take int
		if d.plainLeft > 0 {
			take = min(d.plainLeft, length-at)
			d.plainLeft -= take
		} else {
			take = min(d.bodyLeft, length-at)
			if err := d.decryptRange(data[at : at+take]); err != nil {
				return err
			}
		}
		at += take
		d.position += int64(take)
		d.bodyLeft -= take
		if d.bodyLeft == 0 {
			d.headerLength = 0
		}
	}
	return nil
}

func (d *xlsDecryptor) startBody() {
	id := binary.LittleEndian.Uint16(d.header[:])
	d.bodyLeft = int(binary.LittleEndian.Uint16(d.header[2:]))
	d.plainLeft = plainRecordBytes(id, d.bodyLeft)
	if d.position < d.encryption.from {
		d.plainLeft = d.bodyLeft
	}
	if d.bodyLeft == 0 {
		d.headerLength = 0
	}
}

func (d *xlsDecryptor) decryptRange(data []byte) error {
	position := d.position
	for len(data) > 0 {
		block := position / xlsKeyBlockBytes
		if block != d.block {
			stream, err := d.encryption.keys.blockCipher(uint32(block))
			if err != nil {
				return err
			}
			d.stream = stream
			d.block = block
			d.cipherPosition = block * xlsKeyBlockBytes
		}
		if d.cipherPosition < position {
			skip := d.skipped[:position-d.cipherPosition]
			d.stream.XORKeyStream(skip, skip)
		}
		take := int(min(int64(len(data)), (block+1)*xlsKeyBlockBytes-position))
		d.stream.XORKeyStream(data[:take], data[:take])
		data = data[take:]
		position += int64(take)
		d.cipherPosition = position
	}
	return nil
}

func (c *compoundFile) workbookStream(offset, end int64, budget *readBudget, encryption *xlsEncryption, deliver func(chunk []byte) error) error {
	if encryption == nil {
		return c.readStream(offset, end, budget, deliver)
	}
	decryptor := newXlsDecryptor(*encryption, offset)
	var block []byte
	return c.readStream(offset, end, budget, func(piece []byte) error {
		if len(piece) > cap(block) {
			block = make([]byte, max(len(piece), readBlockBytes))
		}
		plain := block[:copy(block[:len(piece)], piece)]
		if err := decryptor.decrypt(plain); err != nil {
			return err
		}
		return deliver(plain)
	})
}
