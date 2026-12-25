package xlsx

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

type agileBuild struct {
	hash        string
	keyBits     int
	spinCount   int
	saltSize    int
	streamBytes int
}

type encryptedStreams struct {
	info []byte
	pkg  []byte
}

const (
	testEncryptionNamespace = "http://schemas.microsoft.com/office/2006/encryption"
	testPasswordNamespace   = "http://schemas.microsoft.com/office/2006/keyEncryptor/password"
)

func testHash(name string) func() hash.Hash {
	switch strings.ReplaceAll(name, "-", "") {
	case "SHA1":
		return sha1.New
	case "SHA256":
		return sha256.New
	case "SHA384":
		return sha512.New384
	}
	return sha512.New
}

func testDigest(newHash func() hash.Hash, parts ...[]byte) []byte {
	state := newHash()
	for _, part := range parts {
		state.Write(part)
	}
	return state.Sum(nil)
}

func testLE32(value uint32) []byte {
	return binary.LittleEndian.AppendUint32(nil, value)
}

func testLE16(value uint16) []byte {
	return binary.LittleEndian.AppendUint16(nil, value)
}

func testSized(value []byte, length int, filler byte) []byte {
	result := bytes.Repeat([]byte{filler}, length)
	copy(result, value)
	return result
}

func testRandom(length int) []byte {
	value := make([]byte, length)
	rand.Read(value)
	return value
}

func testUTF16(text string) []byte {
	var result []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		result = binary.LittleEndian.AppendUint16(result, unit)
	}
	return result
}

func testBlock(t testing.TB, key []byte) cipher.Block {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	return block
}

func testCBC(t testing.TB, key, iv, data []byte) []byte {
	t.Helper()
	padded := testSized(data, (len(data)+15)/16*16, 0)
	cipher.NewCBCEncrypter(testBlock(t, key), iv).CryptBlocks(padded, padded)
	return padded
}

func testECB(t testing.TB, key, data []byte) []byte {
	t.Helper()
	block := testBlock(t, key)
	padded := testSized(data, (len(data)+15)/16*16, 0)
	for at := 0; at < len(padded); at += 16 {
		block.Encrypt(padded[at:at+16], padded[at:at+16])
	}
	return padded
}

func testIterated(newHash func() hash.Hash, salt []byte, password string, rounds int) []byte {
	value := testDigest(newHash, salt, testUTF16(password))
	for round := 0; round < rounds; round++ {
		value = testDigest(newHash, testLE32(uint32(round)), value)
	}
	return value
}

func buildAgile(t testing.TB, password string, plain []byte, options agileBuild) encryptedStreams {
	t.Helper()
	if options.hash == "" {
		options.hash = "SHA512"
	}
	if options.keyBits == 0 {
		options.keyBits = 256
	}
	if options.spinCount == 0 {
		options.spinCount = 100
	}
	if options.saltSize == 0 {
		options.saltSize = 16
	}
	newHash := testHash(options.hash)
	keyBytes := options.keyBits / 8
	hashSize := newHash().Size()
	keySalt, passwordSalt, packageKey := testRandom(options.saltSize), testRandom(options.saltSize), testRandom(keyBytes)

	last := testIterated(newHash, passwordSalt, password, options.spinCount)
	passwordIV := testSized(passwordSalt, 16, 0x36)
	sealed := func(blockKey []byte, value []byte) string {
		key := testSized(testDigest(newHash, last, blockKey), keyBytes, 0x36)
		return base64.StdEncoding.EncodeToString(testCBC(t, key, passwordIV, value))
	}
	verifier := testRandom(options.saltSize)
	verifierInput := sealed([]byte{0xfe, 0xa7, 0xd2, 0x76, 0x3b, 0x4b, 0x9e, 0x79}, verifier)
	verifierHash := sealed([]byte{0xd7, 0xaa, 0x0f, 0x6d, 0x30, 0x61, 0x34, 0x4e}, testDigest(newHash, verifier))
	keyValue := sealed([]byte{0x14, 0x6e, 0x0b, 0xe7, 0xab, 0xac, 0xd0, 0xd6}, packageKey)

	pkg := binary.LittleEndian.AppendUint64(nil, uint64(len(plain)))
	for segment := 0; segment*4096 < len(plain); segment++ {
		iv := testSized(testDigest(newHash, keySalt, testLE32(uint32(segment))), 16, 0x36)
		pkg = append(pkg, testCBC(t, packageKey, iv, plain[segment*4096:min(len(plain), segment*4096+4096)])...)
	}
	if options.streamBytes != 0 {
		pkg = testSized(pkg, options.streamBytes, 0x5a)
	}

	hmacKey := testRandom(hashSize)
	mac := hmac.New(newHash, hmacKey)
	mac.Write(pkg)
	integrity := func(blockKey, value []byte) string {
		iv := testSized(testDigest(newHash, keySalt, blockKey), 16, 0x36)
		return base64.StdEncoding.EncodeToString(testCBC(t, packageKey, iv, value))
	}

	attributes := fmt.Sprintf(`saltSize="%d" blockSize="16" keyBits="%d" hashSize="%d" cipherAlgorithm="AES" cipherChaining="ChainingModeCBC" hashAlgorithm="%s"`,
		options.saltSize, options.keyBits, hashSize, options.hash)
	xml := "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>\r\n" +
		`<encryption xmlns="` + testEncryptionNamespace + `" xmlns:p="` + testPasswordNamespace + `">` +
		`<keyData ` + attributes + ` saltValue="` + base64.StdEncoding.EncodeToString(keySalt) + `"/>` +
		`<dataIntegrity encryptedHmacKey="` + integrity([]byte{0x5f, 0xb2, 0xad, 0x01, 0x0c, 0xb9, 0xe1, 0xf6}, hmacKey) +
		`" encryptedHmacValue="` + integrity([]byte{0xa0, 0x67, 0x7f, 0x02, 0xb2, 0x2c, 0x84, 0x33}, mac.Sum(nil)) + `"/>` +
		`<keyEncryptors><keyEncryptor uri="` + testPasswordNamespace + `">` +
		fmt.Sprintf(`<p:encryptedKey spinCount="%d" `, options.spinCount) + attributes + ` saltValue="` + base64.StdEncoding.EncodeToString(passwordSalt) +
		`" encryptedVerifierHashInput="` + verifierInput + `" encryptedVerifierHashValue="` + verifierHash + `" encryptedKeyValue="` + keyValue + `"/>` +
		`</keyEncryptor></keyEncryptors></encryption>`
	return encryptedStreams{info: agileInfo(xml), pkg: pkg}
}

func agileInfo(xml string) []byte {
	return append([]byte{4, 0, 4, 0, 0x40, 0, 0, 0}, xml...)
}

func buildStandard(t testing.TB, password string, plain []byte, keyBits int) encryptedStreams {
	t.Helper()
	salt := testRandom(16)
	final := testDigest(sha1.New, testIterated(sha1.New, salt, password, 50000), testLE32(0))
	half := func(filler byte) []byte {
		block := bytes.Repeat([]byte{filler}, 64)
		for index := range final {
			block[index] ^= final[index]
		}
		return testDigest(sha1.New, block)
	}
	key := append(half(0x36), half(0x5c)...)[:keyBits/8]
	verifier := testRandom(16)
	name := testUTF16("Microsoft Enhanced RSA and AES Cryptographic Provider\x00")
	header := slices.Concat(testLE32(0x24), testLE32(0), testLE32(uint32(0x660e+(keyBits-128)/64)), testLE32(0x8004), testLE32(uint32(keyBits)), testLE32(0x18), testLE32(0), testLE32(0), name)
	info := slices.Concat([]byte{3, 0, 2, 0}, testLE32(0x24), testLE32(uint32(len(header))), header,
		testLE32(16), salt, testECB(t, key, verifier), testLE32(20), testECB(t, key, testDigest(sha1.New, verifier)))
	return encryptedStreams{info: info, pkg: append(binary.LittleEndian.AppendUint64(nil, uint64(len(plain))), testECB(t, key, plain)...)}
}

func encryptedFile(streams encryptedStreams, options cfbOptions) []byte {
	return buildCfb([]cfbStreamSpec{{name: "EncryptionInfo", data: streams.info}, {name: "EncryptedPackage", data: streams.pkg}}, options)
}

func encryptedBytes(t testing.TB, plain []byte, password string) []byte {
	t.Helper()
	return encryptedFile(buildAgile(t, password, plain, agileBuild{}), cfbOptions{})
}

type xlsEncryptionKind struct {
	cryptoAPI bool
	keyBits   int
}

var xlsKinds = map[string]xlsEncryptionKind{
	"RC4":           {},
	"CryptoAPI 40":  {cryptoAPI: true, keyBits: 40},
	"CryptoAPI 56":  {cryptoAPI: true, keyBits: 56},
	"CryptoAPI 128": {cryptoAPI: true, keyBits: 128},
}

func testKeyStream(t testing.TB, key []byte, length int) []byte {
	t.Helper()
	stream, err := rc4.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	result := make([]byte, length)
	stream.XORKeyStream(result, result)
	return result
}

func testXOR(data, mask []byte) []byte {
	result := make([]byte, len(data))
	for index := range data {
		result[index] = data[index] ^ mask[index]
	}
	return result
}

func filePassBody(t testing.TB, password string, kind xlsEncryptionKind) ([]byte, func(block uint32) []byte) {
	t.Helper()
	salt, verifier := testRandom(16), testRandom(16)
	if !kind.cryptoAPI {
		first := testDigest(md5.New, testUTF16(password))[:5]
		var repeated []byte
		for range 16 {
			repeated = append(append(repeated, first...), salt...)
		}
		second := testDigest(md5.New, repeated)[:5]
		blockKey := func(block uint32) []byte { return testDigest(md5.New, second, testLE32(block)) }
		sealed := append(slices.Clone(verifier), testDigest(md5.New, verifier)...)
		body := slices.Concat(testLE16(1), testLE16(1), testLE16(1), salt, testXOR(sealed, testKeyStream(t, blockKey(0), len(sealed))))
		return body, blockKey
	}
	start := testDigest(sha1.New, salt, testUTF16(password))
	blockKey := func(block uint32) []byte {
		full := testDigest(sha1.New, start, testLE32(block))
		if kind.keyBits == 40 {
			return testSized(full[:5], 16, 0)
		}
		return full[:kind.keyBits/8]
	}
	sealed := append(slices.Clone(verifier), testDigest(sha1.New, verifier)...)
	hidden := testXOR(sealed, testKeyStream(t, blockKey(0), len(sealed)))
	name := testUTF16("Microsoft Enhanced Cryptographic Provider v1.0\x00")
	header := slices.Concat(testLE32(4), testLE32(0), testLE32(0x6801), testLE32(0x8004), testLE32(uint32(kind.keyBits)), testLE32(1), testLE32(0), testLE32(0), name)
	body := slices.Concat(testLE16(1), testLE16(2), testLE16(2), testLE32(4), testLE32(uint32(len(header))), header,
		testLE32(16), salt, hidden[:16], testLE32(20), hidden[16:])
	return body, blockKey
}

func encryptXlsStream(t testing.TB, plain []byte, blockKey func(uint32) []byte, from int) []byte {
	t.Helper()
	hidden := make([]bool, len(plain))
	for at := 0; at+4 <= len(plain); {
		id := binary.LittleEndian.Uint16(plain[at:])
		length := int(binary.LittleEndian.Uint16(plain[at+2:]))
		if at >= from && !slices.Contains([]uint16{2057, 47, 404, 405, 225, 406, 312}, id) {
			first := at + 4
			if id == 133 {
				first += 4
			}
			for index := first; index < at+4+length && index < len(plain); index++ {
				hidden[index] = true
			}
		}
		at += 4 + length
	}
	out := slices.Clone(plain)
	for block := 0; block*1024 < len(plain); block++ {
		stream := testKeyStream(t, blockKey(uint32(block)), 1024)
		for at := block * 1024; at < min(len(plain), (block+1)*1024); at++ {
			if hidden[at] {
				out[at] ^= stream[at-block*1024]
			}
		}
	}
	return out
}

type encryptedXls struct {
	file     []byte
	stream   []byte
	plain    []byte
	filePass []byte
	from     int
}

func buildEncryptedXls(t testing.TB, spec xlsSpec, password string, kind xlsEncryptionKind, options cfbOptions) encryptedXls {
	t.Helper()
	body, blockKey := filePassBody(t, password, kind)
	spec.filePass = body
	plain := buildWorkbookStream(spec)
	if len(plain) < 4096 && !options.hasMinimum {
		plain = testSized(plain, 4096, 0)
	}
	from := 4 + int(binary.LittleEndian.Uint16(plain[2:])) + 4 + len(body)
	stream := encryptXlsStream(t, plain, blockKey, from)
	return encryptedXls{file: buildCfb([]cfbStreamSpec{{name: "Workbook", data: stream}}, options), stream: stream, plain: plain, filePass: body, from: from}
}
