package xlsx

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

const (
	maxEncryptionInfoBytes = 65536
	maxSpinCount           = 1000000
	standardSpinCount      = 50000
	maxKeyEncryptors       = 16
	maxSaltBytes           = 64
	minEncryptedValueBytes = 16
	maxEncryptedValueBytes = 128
	minStandardHeaderBytes = 32
	maxStandardHeaderBytes = 1024
	standardVerifierBytes  = 72
	standardSaltBytes      = 16
	standardHashBytes      = 20
	minPackageBytes        = 22
	maxShownUnits          = 64
	maxShownDigits         = 20
	packageSizeBytes       = 8

	agileReserved = 0x40
	flagCryptoAPI = 0x04
	flagExternal  = 0x10
	flagAES       = 0x20
	algAES128     = 0x660e
	algSHA1       = 0x8004

	encryptionSpace uint8 = 1
	passwordSpace   uint8 = 2
)

var encryptionNamespaces = []string{
	"http://schemas.microsoft.com/office/2006/encryption",
	"http://schemas.microsoft.com/office/2006/keyEncryptor/password",
}

type agileEncryption struct {
	dataHash           officeHash
	dataKeyBytes       int
	dataSalt           []byte
	passwordHash       officeHash
	passwordKeyBytes   int
	passwordSalt       []byte
	spinCount          int
	verifierInput      []byte
	verifierHash       []byte
	keyValue           []byte
	encryptedHmacKey   []byte
	encryptedHmacValue []byte
}

type standardEncryption struct {
	keyBytes     int
	salt         []byte
	verifier     []byte
	verifierHash []byte
}

type encryptionInfo struct {
	agile    *agileEncryption
	standard *standardEncryption
}

func damagedEncryption() *ReadError {
	return readError(CodeBadZip, "The encrypted file is damaged, or a program changed it after the encryption.")
}

func shownName(name string) string {
	units := 0
	for index, character := range name {
		units += utf16.RuneLen(character)
		if units > maxShownUnits {
			return name[:index]
		}
	}
	return name
}

func unsupportedEncryption(name string) *ReadError {
	return readError(CodeUnsupported, fmt.Sprintf("The file uses the encryption \"%s\". The reader opens AES files of Excel 2007 and later.", strings.Clone(shownName(name))))
}

func encryptionInfoTooLarge() *ReadError {
	return readError(CodeLimit, fmt.Sprintf("The EncryptionInfo stream has more than %d bytes.", maxEncryptionInfoBytes))
}

func parseEncryptionInfo(info []byte) (*encryptionInfo, error) {
	if len(info) > maxEncryptionInfoBytes {
		return nil, encryptionInfoTooLarge()
	}
	if len(info) < 8 {
		return nil, damagedEncryption()
	}
	major := binary.LittleEndian.Uint16(info)
	minor := binary.LittleEndian.Uint16(info[2:])
	if major == 4 && minor == 4 {
		agile, err := parseAgileEncryption(info)
		if err != nil {
			return nil, err
		}
		return &encryptionInfo{agile: agile}, nil
	}
	if major >= 2 && major <= 4 && minor == 2 {
		standard, err := parseStandardEncryption(info)
		if err != nil {
			return nil, err
		}
		return &encryptionInfo{standard: standard}, nil
	}
	return nil, unsupportedEncryption(fmt.Sprintf("version %d.%d", major, minor))
}

func packagePlainSize(start []byte, streamBytes int64) (int64, error) {
	if len(start) < packageSizeBytes || streamBytes < packageSizeBytes {
		return 0, damagedEncryption()
	}
	size := binary.LittleEndian.Uint64(start)
	room := (streamBytes - packageSizeBytes) / officeIVBytes * officeIVBytes
	if size < minPackageBytes || size > uint64(room) {
		return 0, damagedEncryption()
	}
	return int64(size), nil
}

func parseStandardEncryption(info []byte) (*standardEncryption, error) {
	if len(info) < 12 {
		return nil, damagedEncryption()
	}
	headerBytes := binary.LittleEndian.Uint32(info[8:])
	if headerBytes < minStandardHeaderBytes || headerBytes > maxStandardHeaderBytes || 12+int(headerBytes) > len(info) {
		return nil, damagedEncryption()
	}
	flags := binary.LittleEndian.Uint32(info[12:])
	algorithm := binary.LittleEndian.Uint32(info[20:])
	hashAlgorithm := binary.LittleEndian.Uint32(info[24:])
	keyBits := binary.LittleEndian.Uint32(info[28:])
	switch {
	case flags&flagExternal != 0:
		return nil, unsupportedEncryption("extensible")
	case flags&flagAES == 0:
		return nil, unsupportedEncryption("RC4")
	case flags&flagCryptoAPI == 0:
		return nil, unsupportedEncryption("AES without CryptoAPI")
	case algorithm < algAES128 || algorithm > algAES128+2:
		return nil, unsupportedEncryption(fmt.Sprintf("algorithm 0x%x", algorithm))
	case keyBits != 128+64*(algorithm-algAES128):
		return nil, unsupportedEncryption(fmt.Sprintf("AES with a key of %d bits", keyBits))
	case hashAlgorithm != algSHA1 && hashAlgorithm != 0:
		return nil, unsupportedEncryption(fmt.Sprintf("hash 0x%x", hashAlgorithm))
	}
	at := 12 + int(headerBytes)
	if at+standardVerifierBytes > len(info) || binary.LittleEndian.Uint32(info[at:]) != standardSaltBytes || binary.LittleEndian.Uint32(info[at+36:]) != standardHashBytes {
		return nil, damagedEncryption()
	}
	return &standardEncryption{
		keyBytes:     int(keyBits / 8),
		salt:         bytes.Clone(info[at+4 : at+20]),
		verifier:     bytes.Clone(info[at+20 : at+36]),
		verifierHash: bytes.Clone(info[at+40 : at+72]),
	}, nil
}

func parseAgileEncryption(info []byte) (*agileEncryption, error) {
	if binary.LittleEndian.Uint32(info[4:]) != agileReserved {
		return nil, damagedEncryption()
	}
	handler := &agileHandler{}
	scanner, err := newNamespaceScanner(handler, "EncryptionInfo", encryptionNamespaces, 0, nil)
	if err != nil {
		return nil, err
	}
	handler.scanner = scanner
	if err := scanner.scan(bytes.NewReader(info[8:])); err != nil {
		var failure *ReadError
		if errors.As(err, &failure) && failure.Code == CodeBadXML {
			return nil, damagedEncryption()
		}
		return nil, err
	}
	return handler.result()
}

type agilePlace uint8

const (
	outsideEncryption agilePlace = iota
	inEncryption
	inKeyEncryptors
	inKeyEncryptor
)

type agileCipher struct {
	hash     officeHash
	hashSize int
	keyBytes int
	salt     []byte
}

type agileHandler struct {
	scanner          *namespaceScanner
	place            agilePlace
	inSkipped        bool
	sawRoot          bool
	sawKeyEncryptors bool
	keyEncryptors    int
	hasKeyData       bool
	hasPasswordKey   bool
	hasIntegrity     bool
	keyData          agileCipher
	passwordKey      agileCipher
	found            agileEncryption
}

func (h *agileHandler) wantsText() bool {
	return false
}

func (h *agileHandler) text(_ []byte) error {
	return nil
}

func (h *agileHandler) close(_ []byte) error {
	switch {
	case h.inSkipped:
		h.inSkipped = false
	case h.place == inKeyEncryptor:
		h.place = inKeyEncryptors
	case h.place == inKeyEncryptors:
		h.place = inEncryption
	default:
		h.place = outsideEncryption
	}
	return nil
}

func (h *agileHandler) skip() {
	h.inSkipped = true
	h.scanner.skipElement()
}

func (h *agileHandler) open(name []byte, attributes *namespaceAttributes) error {
	space := h.scanner.elementSpace
	switch h.place {
	case outsideEncryption:
		if h.sawRoot || space != encryptionSpace || string(name) != "encryption" {
			return damagedEncryption()
		}
		h.sawRoot = true
		h.place = inEncryption
		return nil
	case inEncryption:
		if space == encryptionSpace && string(name) == "keyEncryptors" {
			if h.sawKeyEncryptors {
				return damagedEncryption()
			}
			h.sawKeyEncryptors = true
			h.place = inKeyEncryptors
			return nil
		}
		if err := h.openData(space, name, attributes); err != nil {
			return err
		}
	case inKeyEncryptors:
		if space == encryptionSpace && string(name) == "keyEncryptor" {
			h.keyEncryptors++
			if h.keyEncryptors > maxKeyEncryptors {
				return readError(CodeLimit, fmt.Sprintf("The file has more than %d key encryptors.", maxKeyEncryptors))
			}
			h.place = inKeyEncryptor
			return nil
		}
	case inKeyEncryptor:
		if space == passwordSpace && string(name) == "encryptedKey" {
			if h.hasPasswordKey {
				return damagedEncryption()
			}
			if err := h.openPasswordKey(attributes); err != nil {
				return err
			}
		}
	}
	h.skip()
	return nil
}

func (h *agileHandler) openData(space uint8, name []byte, attributes *namespaceAttributes) error {
	if space != encryptionSpace {
		return nil
	}
	var err error
	switch string(name) {
	case "keyData":
		if h.hasKeyData {
			return damagedEncryption()
		}
		h.hasKeyData = true
		h.keyData, err = agileCipherOf(attributes)
	case "dataIntegrity":
		if h.hasIntegrity {
			return damagedEncryption()
		}
		h.hasIntegrity = true
		if h.found.encryptedHmacKey, err = encryptedAttribute(attributes, "encryptedHmacKey"); err != nil {
			return err
		}
		h.found.encryptedHmacValue, err = encryptedAttribute(attributes, "encryptedHmacValue")
	}
	return err
}

func (h *agileHandler) openPasswordKey(attributes *namespaceAttributes) error {
	h.hasPasswordKey = true
	spinCount, err := numberAttribute(attributes, "spinCount")
	if err != nil {
		return err
	}
	if spinCount > maxSpinCount {
		asked, err := textAttribute(attributes, "spinCount")
		if err != nil {
			return err
		}
		return readError(CodeLimit, fmt.Sprintf("The file asks for %s key rounds. The limit is %d.", asked[:min(len(asked), maxShownDigits)], maxSpinCount))
	}
	h.found.spinCount = int(spinCount)
	if h.passwordKey, err = agileCipherOf(attributes); err != nil {
		return err
	}
	if h.found.verifierInput, err = encryptedAttribute(attributes, "encryptedVerifierHashInput"); err != nil {
		return err
	}
	if h.found.verifierHash, err = encryptedAttribute(attributes, "encryptedVerifierHashValue"); err != nil {
		return err
	}
	h.found.keyValue, err = encryptedAttribute(attributes, "encryptedKeyValue")
	return err
}

func (h *agileHandler) result() (*agileEncryption, error) {
	if !h.hasKeyData {
		return nil, damagedEncryption()
	}
	if !h.hasPasswordKey {
		return nil, unsupportedEncryption("agile without a password key")
	}
	if !h.hasIntegrity {
		return nil, damagedEncryption()
	}
	found := h.found
	tooShort := len(found.verifierInput) < len(h.passwordKey.salt) || len(found.verifierHash) < h.passwordKey.hashSize ||
		len(found.keyValue) < h.keyData.keyBytes || len(found.encryptedHmacKey) < h.keyData.hashSize || len(found.encryptedHmacValue) < h.keyData.hashSize
	if tooShort {
		return nil, damagedEncryption()
	}
	found.dataHash, found.dataKeyBytes, found.dataSalt = h.keyData.hash, h.keyData.keyBytes, h.keyData.salt
	found.passwordHash, found.passwordKeyBytes, found.passwordSalt = h.passwordKey.hash, h.passwordKey.keyBytes, h.passwordKey.salt
	return &found, nil
}

func textAttribute(attributes *namespaceAttributes, name string) (string, error) {
	value, found := attributes.getIn(noNamespace, name)
	if !found {
		return "", damagedEncryption()
	}
	return string(value), nil
}

func numberAttribute(attributes *namespaceAttributes, name string) (uint64, error) {
	value, err := textAttribute(attributes, name)
	if err != nil {
		return 0, err
	}
	if !decimalDigits(value) {
		return 0, damagedEncryption()
	}
	number := uint64(0)
	for index := 0; index < len(value); index++ {
		number = min(number*10+uint64(value[index]-'0'), 1<<32)
	}
	return number, nil
}

func decimalDigits(value string) bool {
	for index := 0; index < len(value); index++ {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}
	return value != ""
}

func base64Attribute(attributes *namespaceAttributes, name string, minBytes, maxBytes int) ([]byte, error) {
	value, found := attributes.getIn(noNamespace, name)
	if !found || len(value) > (maxBytes+2)/3*4 || len(value)%4 != 0 {
		return nil, damagedEncryption()
	}
	padding := 0
	for padding < 2 && padding < len(value) && value[len(value)-1-padding] == '=' {
		padding++
	}
	for _, code := range value[:len(value)-padding] {
		if !(code >= 'A' && code <= 'Z' || code >= 'a' && code <= 'z' || code >= '0' && code <= '9' || code == '+' || code == '/') {
			return nil, damagedEncryption()
		}
	}
	size := len(value)/4*3 - padding
	if size < minBytes || size > maxBytes {
		return nil, damagedEncryption()
	}
	decoded := make([]byte, base64.StdEncoding.DecodedLen(len(value)))
	count, err := base64.StdEncoding.Decode(decoded, value)
	if err != nil || count != size {
		return nil, damagedEncryption()
	}
	return decoded[:count], nil
}

func encryptedAttribute(attributes *namespaceAttributes, name string) ([]byte, error) {
	value, err := base64Attribute(attributes, name, minEncryptedValueBytes, maxEncryptedValueBytes)
	if err != nil {
		return nil, err
	}
	if len(value)%officeIVBytes != 0 {
		return nil, damagedEncryption()
	}
	return value, nil
}

func officeHashOf(name string) (officeHash, bool) {
	switch name {
	case "SHA1", "SHA-1":
		return officeSHA1, true
	case "SHA256", "SHA-256":
		return officeSHA256, true
	case "SHA384", "SHA-384":
		return officeSHA384, true
	case "SHA512", "SHA-512":
		return officeSHA512, true
	}
	return 0, false
}

func requireName(attributes *namespaceAttributes, name, want string) error {
	value, err := textAttribute(attributes, name)
	if err != nil {
		return err
	}
	if value != want {
		return unsupportedEncryption(value)
	}
	return nil
}

func agileCipherOf(attributes *namespaceAttributes) (agileCipher, error) {
	var result agileCipher
	saltSize, err := numberAttribute(attributes, "saltSize")
	if err != nil {
		return result, err
	}
	if saltSize > maxSaltBytes {
		return result, unsupportedEncryption(fmt.Sprintf("salt of more than %d bytes", maxSaltBytes))
	}
	if saltSize == 0 {
		return result, damagedEncryption()
	}
	blockSize, err := numberAttribute(attributes, "blockSize")
	if err != nil {
		return result, err
	}
	if blockSize != officeIVBytes {
		asked, _ := textAttribute(attributes, "blockSize")
		return result, unsupportedEncryption("block of " + asked + " bytes")
	}
	keyBits, err := numberAttribute(attributes, "keyBits")
	if err != nil {
		return result, err
	}
	if keyBits != 128 && keyBits != 192 && keyBits != 256 {
		asked, _ := textAttribute(attributes, "keyBits")
		return result, unsupportedEncryption("key of " + asked + " bits")
	}
	if err := requireName(attributes, "cipherAlgorithm", "AES"); err != nil {
		return result, err
	}
	if err := requireName(attributes, "cipherChaining", "ChainingModeCBC"); err != nil {
		return result, err
	}
	hashName, err := textAttribute(attributes, "hashAlgorithm")
	if err != nil {
		return result, err
	}
	algorithm, known := officeHashOf(hashName)
	if !known {
		return result, unsupportedEncryption(hashName)
	}
	hashSize, err := numberAttribute(attributes, "hashSize")
	if err != nil {
		return result, err
	}
	size := algorithm.new().Size()
	if hashSize != uint64(size) {
		return result, damagedEncryption()
	}
	salt, err := base64Attribute(attributes, "saltValue", int(saltSize), int(saltSize))
	if err != nil {
		return result, err
	}
	return agileCipher{hash: algorithm, hashSize: size, keyBytes: int(keyBits / 8), salt: salt}, nil
}
