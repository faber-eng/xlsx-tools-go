package xlsx

import (
	"bytes"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"sync"
)

const (
	filePassXOR              = 0
	filePassRC4              = 1
	filePassXORBytes         = 6
	filePassRC4Bytes         = 54
	filePassCryptoAPIBytes   = 74
	filePassSaltBytes        = 16
	filePassVerifierBytes    = 16
	xlsShortKeyBytes         = 5
	xlsPaddedKeyBytes        = 16
	xlsRepeatedHashes        = 16
	xlsDefaultKeyBits        = 40
	xlsMaxKeyBits            = 128
	algRC4                   = 0x6801
	cryptoAPIMinorVersion    = 2
	cryptoAPIFirstMajor      = 2
	cryptoAPILastMajor       = 4
	filePassCryptoAPIMinimum = filePassCryptoAPIBytes + minStandardHeaderBytes
)

type filePass struct {
	cryptoAPI    bool
	keyBytes     int
	salt         []byte
	verifier     []byte
	verifierHash []byte
}

func damagedFilePass() *ReadError {
	return badXLS("The FILEPASS record of the .xls file is damaged.")
}

func unsupportedXls(name string) *ReadError {
	return readError(CodeUnsupported, fmt.Sprintf("The .xls file uses %s. The reader does not open it. Save the file again in Excel.", name))
}

func parseFilePass(body []byte) (filePass, error) {
	if len(body) < filePassXORBytes {
		return filePass{}, damagedFilePass()
	}
	switch binary.LittleEndian.Uint16(body) {
	case filePassXOR:
		if len(body) != filePassXORBytes {
			return filePass{}, damagedFilePass()
		}
		return filePass{}, unsupportedXls("XOR obfuscation")
	case filePassRC4:
	default:
		return filePass{}, damagedFilePass()
	}
	major := binary.LittleEndian.Uint16(body[2:])
	minor := binary.LittleEndian.Uint16(body[4:])
	if major == 1 && minor == 1 {
		if len(body) != filePassRC4Bytes {
			return filePass{}, damagedFilePass()
		}
		return filePass{keyBytes: md5.Size, salt: bytes.Clone(body[6:22]), verifier: bytes.Clone(body[22:38]), verifierHash: bytes.Clone(body[38:54])}, nil
	}
	if major >= cryptoAPIFirstMajor && major <= cryptoAPILastMajor && minor == cryptoAPIMinorVersion {
		return parseCryptoAPIFilePass(body)
	}
	return filePass{}, unsupportedXls(fmt.Sprintf("the encryption version %d.%d", major, minor))
}

func parseCryptoAPIFilePass(body []byte) (filePass, error) {
	if len(body) < filePassCryptoAPIMinimum {
		return filePass{}, damagedFilePass()
	}
	headerBytes := binary.LittleEndian.Uint32(body[10:])
	if headerBytes < minStandardHeaderBytes || headerBytes > maxStandardHeaderBytes || len(body) != filePassCryptoAPIBytes+int(headerBytes) {
		return filePass{}, damagedFilePass()
	}
	flags := binary.LittleEndian.Uint32(body[14:])
	algorithm := binary.LittleEndian.Uint32(body[22:])
	hashAlgorithm := binary.LittleEndian.Uint32(body[26:])
	keyBits := binary.LittleEndian.Uint32(body[30:])
	if keyBits == 0 {
		keyBits = xlsDefaultKeyBits
	}
	switch {
	case flags&flagCryptoAPI == 0 || flags&(flagAES|flagExternal) != 0 || algorithm != algRC4:
		return filePass{}, unsupportedXls("an encryption that is not RC4")
	case hashAlgorithm != algSHA1:
		return filePass{}, unsupportedXls(fmt.Sprintf("the hash 0x%x", hashAlgorithm))
	case keyBits < xlsDefaultKeyBits || keyBits > xlsMaxKeyBits || keyBits%8 != 0:
		return filePass{}, unsupportedXls(fmt.Sprintf("RC4 with a key of %d bits", keyBits))
	}
	at := 14 + int(headerBytes)
	if binary.LittleEndian.Uint32(body[at:]) != filePassSaltBytes || binary.LittleEndian.Uint32(body[at+36:]) != sha1.Size {
		return filePass{}, damagedFilePass()
	}
	return filePass{
		cryptoAPI:    true,
		keyBytes:     int(keyBits / 8),
		salt:         bytes.Clone(body[at+4 : at+20]),
		verifier:     bytes.Clone(body[at+20 : at+36]),
		verifierHash: bytes.Clone(body[at+40 : at+60]),
	}, nil
}

type xlsKeys struct {
	mutex     sync.Mutex
	cryptoAPI bool
	keyBytes  int
	base      []byte
	cleared   bool
}

func (k *xlsKeys) blockInput(block uint32) ([]byte, error) {
	k.mutex.Lock()
	defer k.mutex.Unlock()
	if k.cleared {
		return nil, closedError()
	}
	input := make([]byte, len(k.base)+4)
	copy(input, k.base)
	binary.LittleEndian.PutUint32(input[len(k.base):], block)
	return input, nil
}

func (k *xlsKeys) blockCipher(block uint32) (*rc4.Cipher, error) {
	input, err := k.blockInput(block)
	if err != nil {
		return nil, err
	}
	var digest []byte
	if k.cryptoAPI {
		sum := sha1.Sum(input)
		digest = sum[:]
	} else if digest, err = md5Sum(input); err != nil {
		return nil, err
	}
	clear(input)
	key := digest[:k.keyBytes]
	if k.keyBytes == xlsShortKeyBytes {
		key = make([]byte, xlsPaddedKeyBytes)
		copy(key, digest[:xlsShortKeyBytes])
	}
	stream, err := rc4.NewCipher(key)
	clear(key)
	clear(digest)
	if err != nil {
		return nil, refusedCipher(err)
	}
	return stream, nil
}

func (k *xlsKeys) clear() {
	k.mutex.Lock()
	defer k.mutex.Unlock()
	k.cleared = true
	clear(k.base)
}

func md5Sum(data []byte) ([]byte, error) {
	state := md5.New()
	if _, err := state.Write(data); err != nil {
		return nil, unsupportedXls("RC4 with MD5, which this Go runtime does not permit")
	}
	return state.Sum(nil), nil
}

func deriveXlsKeys(pass filePass, password string) (*xlsKeys, error) {
	units := passwordUnits(password)
	defer clear(units)
	if pass.cryptoAPI {
		return &xlsKeys{cryptoAPI: true, keyBytes: pass.keyBytes, base: officeSHA1.digest(pass.salt, units)}, nil
	}
	first, err := md5Sum(units)
	if err != nil {
		return nil, err
	}
	repeated := make([]byte, 0, (xlsShortKeyBytes+filePassSaltBytes)*xlsRepeatedHashes)
	for range xlsRepeatedHashes {
		repeated = append(append(repeated, first[:xlsShortKeyBytes]...), pass.salt...)
	}
	second, err := md5Sum(repeated)
	clear(first)
	clear(repeated)
	if err != nil {
		return nil, err
	}
	return &xlsKeys{keyBytes: pass.keyBytes, base: second[:xlsShortKeyBytes]}, nil
}

func (k *xlsKeys) opens(pass filePass) (bool, error) {
	stream, err := k.blockCipher(0)
	if err != nil {
		return false, err
	}
	verifier := bytes.Clone(pass.verifier)
	expected := bytes.Clone(pass.verifierHash)
	stream.XORKeyStream(verifier[:filePassVerifierBytes], verifier[:filePassVerifierBytes])
	stream.XORKeyStream(expected, expected)
	var actual []byte
	if pass.cryptoAPI {
		actual = officeSHA1.digest(verifier, nil)
	} else if actual, err = md5Sum(verifier); err != nil {
		return false, err
	}
	right := subtle.ConstantTimeCompare(actual, expected) == 1
	clear(verifier)
	clear(expected)
	clear(actual)
	return right, nil
}

func unlockXls(pass filePass, password string) (*xlsKeys, error) {
	for _, candidate := range passwordsToTry(0, password) {
		keys, err := deriveXlsKeys(pass, candidate)
		if err != nil {
			return nil, err
		}
		right, err := keys.opens(pass)
		if err != nil {
			return nil, err
		}
		if right {
			return keys, nil
		}
		keys.clear()
	}
	return nil, passwordError(password)
}
