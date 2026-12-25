package xlsx

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf16"
)

const (
	writeSpinCount     = 100000
	writePackageBytes  = 32
	writeSaltBytes     = 16
	writeHMACBytes     = 64
	writeVersionHeader = "\x04\x00\x04\x00\x40\x00\x00\x00"

	writeCipherAttributes = `saltSize="16" blockSize="16" keyBits="256" hashSize="64" cipherAlgorithm="AES" cipherChaining="ChainingModeCBC" hashAlgorithm="SHA512"`
)

type writeKeys struct {
	block         cipher.Block
	keySalt       []byte
	passwordSalt  []byte
	verifierInput []byte
	verifierHash  []byte
	keyValue      []byte
}

func checkOutputPassword(password string) error {
	if password == "" {
		return nil
	}
	if err := checkPassword(password); err != nil {
		return err
	}
	if password == fixedPassword {
		return errors.New("xlsx: Password must not be the fixed password of Excel. Excel opens such a file without a question, so it protects nothing")
	}
	return nil
}

func randomBytes(random io.Reader, length int) ([]byte, error) {
	value := make([]byte, length)
	if _, err := io.ReadFull(random, value); err != nil {
		return nil, fmt.Errorf("xlsx: cannot make random values: %w", err)
	}
	return value, nil
}

func encryptCBC(block cipher.Block, iv, data []byte) []byte {
	result := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(result, data)
	return result
}

func newWriteKeys(random io.Reader, password string) (*writeKeys, error) {
	packageKey, err := randomBytes(random, writePackageBytes)
	if err != nil {
		return nil, err
	}
	defer clear(packageKey)
	keys := &writeKeys{}
	if keys.keySalt, err = randomBytes(random, writeSaltBytes); err != nil {
		return nil, err
	}
	if keys.passwordSalt, err = randomBytes(random, writeSaltBytes); err != nil {
		return nil, err
	}
	if keys.block, err = aes.NewCipher(packageKey); err != nil {
		return nil, fmt.Errorf("xlsx: cannot encrypt the file: %w", err)
	}
	if err := keys.sealPackageKey(random, password, packageKey); err != nil {
		return nil, err
	}
	return keys, nil
}

func (k *writeKeys) sealPackageKey(random io.Reader, password string, packageKey []byte) error {
	last := spinPasswordHash(officeSHA512, k.passwordSalt, password, writeSpinCount)
	defer clear(last)
	verifier, err := randomBytes(random, writeSaltBytes)
	if err != nil {
		return err
	}
	defer clear(verifier)
	seal := func(blockKey, value []byte) ([]byte, error) {
		key := fitKey(officeSHA512.digest(last, blockKey), writePackageBytes)
		defer clear(key)
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("xlsx: cannot encrypt the file: %w", err)
		}
		return encryptCBC(block, k.passwordSalt, value), nil
	}
	if k.verifierInput, err = seal(verifierInputBlock, verifier); err != nil {
		return err
	}
	if k.verifierHash, err = seal(verifierHashBlock, officeSHA512.digest(verifier, nil)); err != nil {
		return err
	}
	k.keyValue, err = seal(keyValueBlock, packageKey)
	return err
}

func (k *writeKeys) integrityValue(blockKey, value []byte) []byte {
	return encryptCBC(k.block, fitKey(officeSHA512.digest(k.keySalt, blockKey), officeIVBytes), value)
}

func (k *writeKeys) encryptionInfo(hmacKey, hmacValue []byte) []byte {
	encode := base64.StdEncoding.EncodeToString
	return []byte(writeVersionHeader +
		"<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>\r\n" +
		`<encryption xmlns="` + encryptionNamespaces[0] + `" xmlns:p="` + encryptionNamespaces[1] + `">` +
		`<keyData ` + writeCipherAttributes + ` saltValue="` + encode(k.keySalt) + `"/>` +
		`<dataIntegrity encryptedHmacKey="` + encode(k.integrityValue(hmacKeyBlock, hmacKey)) +
		`" encryptedHmacValue="` + encode(k.integrityValue(hmacValueBlock, hmacValue)) + `"/>` +
		`<keyEncryptors><keyEncryptor uri="` + encryptionNamespaces[1] + `">` +
		`<p:encryptedKey spinCount="` + strconv.Itoa(writeSpinCount) + `" ` + writeCipherAttributes + ` saltValue="` + encode(k.passwordSalt) + `" ` +
		`encryptedVerifierHashInput="` + encode(k.verifierInput) + `" ` +
		`encryptedVerifierHashValue="` + encode(k.verifierHash) + `" ` +
		`encryptedKeyValue="` + encode(k.keyValue) + `"/>` +
		`</keyEncryptor></keyEncryptors></encryption>`)
}

func littleEndianNumbers(values ...uint32) []byte {
	result := make([]byte, 0, len(values)*4)
	for _, value := range values {
		result = binary.LittleEndian.AppendUint32(result, value)
	}
	return result
}

func sizedText(text string) []byte {
	units := utf16.Encode([]rune(text))
	result := binary.LittleEndian.AppendUint32(nil, uint32(len(units)*2))
	for _, unit := range units {
		result = binary.LittleEndian.AppendUint16(result, unit)
	}
	for len(result)%4 != 0 {
		result = append(result, 0)
	}
	return result
}

func dataSpaces() compoundNode {
	const (
		space     = "StrongEncryptionDataSpace"
		transform = "StrongEncryptionTransform"
	)
	versions := littleEndianNumbers(1, 1, 1)
	packageName := sizedText("EncryptedPackage")
	spaceName := sizedText(space)
	return compoundStorage("\x06DataSpaces",
		compoundBytes("Version", sizedText("Microsoft.Container.DataSpaces"), versions),
		compoundBytes("DataSpaceMap", littleEndianNumbers(8, 1, uint32(12+len(packageName)+len(spaceName)), 1, 0), packageName, spaceName),
		compoundStorage("DataSpaceInfo", compoundBytes(space, littleEndianNumbers(8, 1), sizedText(transform))),
		compoundStorage("TransformInfo", compoundStorage(transform,
			compoundBytes("\x06Primary", littleEndianNumbers(88, 1), sizedText("{FF9A3F03-56EF-4613-BDD5-5A41C1D07246}"),
				sizedText("Microsoft.Container.EncryptionTransform"), versions, littleEndianNumbers(0, 16, 0, 4)))),
	)
}
