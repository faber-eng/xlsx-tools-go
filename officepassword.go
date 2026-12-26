package xlsx

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"hash"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	fixedPassword         = "VelvetSweatshop"
	maxFixedPasswordSpin  = 100000
	maxPasswordUnits      = 255
	officeSegmentBytes    = 4096
	officeIVBytes         = 16
	officePadByte         = 0x36
	standardOuterPadByte  = 0x5c
	standardPadBlockBytes = 64
)

var (
	verifierInputBlock = []byte{0xfe, 0xa7, 0xd2, 0x76, 0x3b, 0x4b, 0x9e, 0x79}
	verifierHashBlock  = []byte{0xd7, 0xaa, 0x0f, 0x6d, 0x30, 0x61, 0x34, 0x4e}
	keyValueBlock      = []byte{0x14, 0x6e, 0x0b, 0xe7, 0xab, 0xac, 0xd0, 0xd6}
	hmacKeyBlock       = []byte{0x5f, 0xb2, 0xad, 0x01, 0x0c, 0xb9, 0xe1, 0xf6}
	hmacValueBlock     = []byte{0xa0, 0x67, 0x7f, 0x02, 0xb2, 0x2c, 0x84, 0x33}
)

type officeHash uint8

const (
	officeSHA1 officeHash = iota
	officeSHA256
	officeSHA384
	officeSHA512
)

func (h officeHash) new() hash.Hash {
	switch h {
	case officeSHA256:
		return sha256.New()
	case officeSHA384:
		return sha512.New384()
	case officeSHA512:
		return sha512.New()
	}
	return sha1.New()
}

func (h officeHash) digest(first, second []byte) []byte {
	state := h.new()
	state.Write(first)
	state.Write(second)
	return state.Sum(nil)
}

type packageKey struct {
	block     cipher.Block
	chained   bool
	hash      officeHash
	salt      []byte
	hmacKey   []byte
	hmacValue []byte
}

func (k *packageKey) clearIntegrity() {
	clear(k.hmacKey)
	clear(k.hmacValue)
}

func checkPassword(password string) error {
	return checkNamedPassword(password, "Password")
}

func checkNamedPassword(password, name string) error {
	if !utf8.ValidString(password) {
		return errors.New("xlsx: " + name + " must be valid UTF-8 text")
	}
	units := utf16Length(password)
	if units == 0 || units > maxPasswordUnits {
		return errors.New("xlsx: " + name + " must be a string of 1 to 255 UTF-16 units")
	}
	return nil
}

func passwordsToTry(spinCount int, password string) []string {
	var passwords []string
	if password != "" {
		passwords = append(passwords, password)
	}
	if spinCount <= maxFixedPasswordSpin && password != fixedPassword {
		passwords = append(passwords, fixedPassword)
	}
	return passwords
}

func passwordError(password string) *ReadError {
	if password == "" {
		return readError(CodeEncrypted, "The file has a password. Give it with the option WithPassword.")
	}
	return readError(CodeWrongPassword, "The password is wrong.")
}

func passwordUnits(password string) []byte {
	units := utf16.Encode([]rune(password))
	encoded := make([]byte, len(units)*2)
	for index, unit := range units {
		binary.LittleEndian.PutUint16(encoded[index*2:], unit)
	}
	clear(units)
	return encoded
}

func spinPasswordHash(algorithm officeHash, salt []byte, password string, rounds int) []byte {
	units := passwordUnits(password)
	first := algorithm.digest(salt, units)
	clear(units)
	block := make([]byte, 4+len(first))
	copy(block[4:], first)
	state := algorithm.new()
	for round := 0; round < rounds; round++ {
		binary.LittleEndian.PutUint32(block, uint32(round))
		state.Reset()
		state.Write(block)
		state.Sum(block[4:4])
	}
	last := append(first[:0], block[4:]...)
	clear(block)
	return last
}

func fitKey(value []byte, length int) []byte {
	result := make([]byte, length)
	for index := copy(result, value); index < length; index++ {
		result[index] = officePadByte
	}
	clear(value)
	return result
}

func decryptCBC(block cipher.Block, iv, data []byte) []byte {
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, data)
	return plain
}

func decryptECB(block cipher.Block, target, data []byte) {
	for at := 0; at < len(data); at += aes.BlockSize {
		block.Decrypt(target[at:at+aes.BlockSize], data[at:at+aes.BlockSize])
	}
}

func segmentIV(algorithm officeHash, salt []byte, segment uint32) []byte {
	var number [4]byte
	binary.LittleEndian.PutUint32(number[:], segment)
	return fitKey(algorithm.digest(salt, number[:]), officeIVBytes)
}

func (k *packageKey) decryptSegment(target, data []byte, segment uint32) {
	if !k.chained {
		decryptECB(k.block, target, data)
		return
	}
	cipher.NewCBCDecrypter(k.block, segmentIV(k.hash, k.salt, segment)).CryptBlocks(target, data)
}

func unlockPackage(info *encryptionInfo, password string) (*packageKey, error) {
	spinCount := standardSpinCount
	if info.agile != nil {
		spinCount = info.agile.spinCount
	}
	for _, candidate := range passwordsToTry(spinCount, password) {
		var key *packageKey
		var err error
		if info.agile != nil {
			key, err = unlockAgile(info.agile, candidate)
		} else {
			key, err = unlockStandard(info.standard, candidate)
		}
		if err != nil || key != nil {
			return key, err
		}
	}
	return nil, passwordError(password)
}

type agileUnlock struct {
	hash    officeHash
	last    []byte
	iv      []byte
	keySize int
}

func (u agileUnlock) open(blockKey, value []byte) ([]byte, error) {
	key := fitKey(u.hash.digest(u.last, blockKey), u.keySize)
	block, err := aes.NewCipher(key)
	clear(key)
	if err != nil {
		return nil, refusedCipher(err)
	}
	return decryptCBC(block, u.iv, value), nil
}

func (u agileUnlock) verify(key *agileEncryption) (bool, error) {
	input, err := u.open(verifierInputBlock, key.verifierInput)
	if err != nil {
		return false, err
	}
	expected, err := u.open(verifierHashBlock, key.verifierHash)
	if err != nil {
		return false, err
	}
	actual := u.hash.digest(input[:len(key.passwordSalt)], nil)
	right := subtle.ConstantTimeCompare(actual, expected[:len(actual)]) == 1
	clear(input)
	clear(expected)
	clear(actual)
	return right, nil
}

func unlockAgile(info *agileEncryption, password string) (*packageKey, error) {
	last := spinPasswordHash(info.passwordHash, info.passwordSalt, password, info.spinCount)
	defer clear(last)
	unlock := agileUnlock{hash: info.passwordHash, last: last, iv: fitKey(append([]byte(nil), info.passwordSalt...), officeIVBytes), keySize: info.passwordKeyBytes}
	right, err := unlock.verify(info)
	if err != nil || !right {
		return nil, err
	}
	keyValue, err := unlock.open(keyValueBlock, info.keyValue)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(keyValue[:info.dataKeyBytes])
	if err != nil {
		return nil, refusedCipher(err)
	}
	clear(keyValue)
	key := &packageKey{block: block, chained: true, hash: info.dataHash, salt: info.dataSalt}
	key.hmacKey = key.integrityValue(hmacKeyBlock, info.encryptedHmacKey)
	key.hmacValue = key.integrityValue(hmacValueBlock, info.encryptedHmacValue)
	return key, nil
}

func (k *packageKey) integrityValue(blockKey, value []byte) []byte {
	plain := decryptCBC(k.block, fitKey(k.hash.digest(k.salt, blockKey), officeIVBytes), value)
	result := make([]byte, k.hash.new().Size())
	copy(result, plain)
	clear(plain)
	return result
}

func standardHalf(final []byte, pad byte) []byte {
	block := make([]byte, standardPadBlockBytes)
	for index := range block {
		block[index] = pad
	}
	for index := range final {
		block[index] ^= final[index]
	}
	result := officeSHA1.digest(block, nil)
	clear(block)
	return result
}

func unlockStandard(info *standardEncryption, password string) (*packageKey, error) {
	last := spinPasswordHash(officeSHA1, info.salt, password, standardSpinCount)
	final := officeSHA1.digest(last, []byte{0, 0, 0, 0})
	clear(last)
	first := standardHalf(final, officePadByte)
	second := standardHalf(final, standardOuterPadByte)
	derived := append(append([]byte(nil), first...), second...)
	block, err := aes.NewCipher(derived[:info.keyBytes])
	clear(final)
	clear(first)
	clear(second)
	clear(derived)
	if err != nil {
		return nil, refusedCipher(err)
	}
	verifier := make([]byte, len(info.verifier))
	expected := make([]byte, len(info.verifierHash))
	decryptECB(block, verifier, info.verifier)
	decryptECB(block, expected, info.verifierHash)
	actual := officeSHA1.digest(verifier, nil)
	right := subtle.ConstantTimeCompare(actual, expected[:len(actual)]) == 1
	clear(verifier)
	clear(expected)
	clear(actual)
	if !right {
		return nil, nil
	}
	return &packageKey{block: block}, nil
}

func refusedCipher(cause error) *ReadError {
	return readErrorCause(CodeUnsupported, "This Go runtime does not permit the encryption of the file.", cause)
}
