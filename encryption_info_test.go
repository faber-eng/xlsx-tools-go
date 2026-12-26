package xlsx

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func infoCode(info []byte) string {
	_, err := parseEncryptionInfo(info)
	if err == nil {
		return "OK"
	}
	return errorCode(err)
}

func testBase64(length int) string {
	return base64.StdEncoding.EncodeToString(testSized(nil, length, 1))
}

func testElement(name string, attributes map[string]string) string {
	text := "<" + name
	for key, value := range attributes {
		if value != "absent" {
			text += fmt.Sprintf(` %s="%s"`, key, value)
		}
	}
	return text + "/>"
}

func cipherAttributes(changes map[string]string) map[string]string {
	all := map[string]string{"saltSize": "16", "blockSize": "16", "keyBits": "256", "hashSize": "64", "cipherAlgorithm": "AES",
		"cipherChaining": "ChainingModeCBC", "hashAlgorithm": "SHA512", "saltValue": testBase64(16)}
	for key, value := range changes {
		all[key] = value
	}
	return all
}

type infoParts struct {
	keyData    map[string]string
	key        map[string]string
	integrity  map[string]string
	elements   func(keyData, integrity, encryptor string) string
	encryptors func(encryptor string) string
}

func agileXML(parts infoParts) string {
	key := cipherAttributes(map[string]string{"spinCount": "1000", "encryptedVerifierHashInput": testBase64(16), "encryptedVerifierHashValue": testBase64(64), "encryptedKeyValue": testBase64(32)})
	for name, value := range parts.key {
		key[name] = value
	}
	integrity := map[string]string{"encryptedHmacKey": testBase64(64), "encryptedHmacValue": testBase64(64)}
	for name, value := range parts.integrity {
		integrity[name] = value
	}
	encryptor := `<keyEncryptor uri="` + testPasswordNamespace + `">` + testElement("p:encryptedKey", key) + `</keyEncryptor>`
	keyData := testElement("keyData", cipherAttributes(parts.keyData))
	integrityText := testElement("dataIntegrity", integrity)
	encryptors := encryptor
	if parts.encryptors != nil {
		encryptors = parts.encryptors(encryptor)
	}
	body := keyData + integrityText
	if parts.elements != nil {
		body = parts.elements(keyData, integrityText, encryptor)
	}
	return `<encryption xmlns="` + testEncryptionNamespace + `" xmlns:p="` + testPasswordNamespace + `">` + body + "<keyEncryptors>" + encryptors + "</keyEncryptors></encryption>"
}

func agileCode(parts infoParts) string {
	return infoCode(agileInfo(agileXML(parts)))
}

func expectInfo(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %s, want %s", name, got, want)
	}
}

const exampleStandardInfo = "0300020024000000a400000024000000000000000e66000004800000800000001800000" +
	"0e0bc3b07000000004d006900630072006f0073006f00660074002000" +
	"45006e00680061006e006300650064002000520053004100200061006e006400" +
	"20004100450053002000430072007900700074006f0067007200610070006800" +
	"690063002000500072006f007600690064006500720020002800500072006f00" +
	"74006f0074007900700065002900000010000000922550f6b64ffe5bd396df5e" +
	"e917da3abf86e18f649d17d0a541d945cefd960c1400000012ffdc88a1bd2623" +
	"5932271f730b8f794e45dab3ab0804f40bb95046d3914184"

const exampleAgileInfo = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\r\n" +
	`<encryption xmlns="http://schemas.microsoft.com/office/2006/encryption" xmlns:p="http://schemas.microsoft.com/office/2006/keyEncryptor/password">` +
	`<keyData saltSize="16" blockSize="16" keyBits="128" hashSize="20" cipherAlgorithm="AES" cipherChaining="ChainingModeCBC" hashAlgorithm="SHA1" saltValue="/a4iWqPyIvE2cUolJMKrIw=="/>` +
	`<dataIntegrity encryptedHmacKey="uwpAEFW1hQyD2O01kz1lhjevNw0ECyAA0u2OxDygsfY=" encryptedHmacValue="uf6HbJjtryJOjSFqrkqkNQY9NjNQUPI+xck8Q8y4mko="/>` +
	`<keyEncryptors><keyEncryptor uri="http://schemas.microsoft.com/office/2006/keyEncryptor/password">` +
	`<p:encryptedKey spinCount="100000" saltSize="16" blockSize="16" keyBits="128" hashSize="20" cipherAlgorithm="AES" cipherChaining="ChainingModeCBC" hashAlgorithm="SHA1" ` +
	`saltValue="pps6B1bmqCFXgopsm1rWnQ==" encryptedVerifierHashInput="JYU4Q0u2BhqzQA5D4J/voA==" encryptedVerifierHashValue="eB2jX5mvhBJ+9O7ffC+6X2Mydz2glHOXx0T9Pn6nK+w=" ` +
	`encryptedKeyValue="2F86HG+xV3nGa27DElgqgw=="/></keyEncryptor></keyEncryptors></encryption>`

func exampleStandardBytes(t testing.TB) []byte {
	t.Helper()
	info, err := hex.DecodeString(exampleStandardInfo)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestPublishedExampleOfStandardEncryption(t *testing.T) {
	parsed, err := parseEncryptionInfo(exampleStandardBytes(t))
	if err != nil {
		t.Fatal(err)
	}
	info := parsed.standard
	got := fmt.Sprintf("%d %x %x %x", info.keyBytes, info.salt, info.verifier, info.verifierHash)
	want := "16 922550f6b64ffe5bd396df5ee917da3a bf86e18f649d17d0a541d945cefd960c 12ffdc88a1bd26235932271f730b8f794e45dab3ab0804f40bb95046d3914184"
	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestPublishedExampleOfAgileEncryption(t *testing.T) {
	for _, text := range []string{exampleAgileInfo, strings.ReplaceAll(exampleAgileInfo, `"SHA1"`, `"SHA-1"`)} {
		parsed, err := parseEncryptionInfo(agileInfo(text))
		if err != nil {
			t.Fatal(err)
		}
		info := parsed.agile
		encoded := base64.StdEncoding.EncodeToString
		got := fmt.Sprintln(info.dataHash == officeSHA1, info.dataKeyBytes, encoded(info.dataSalt), info.spinCount, encoded(info.passwordSalt),
			encoded(info.verifierInput), len(info.verifierHash), encoded(info.keyValue), len(info.encryptedHmacKey), encoded(info.encryptedHmacValue))
		want := "true 16 /a4iWqPyIvE2cUolJMKrIw== 100000 pps6B1bmqCFXgopsm1rWnQ== JYU4Q0u2BhqzQA5D4J/voA== 32 2F86HG+xV3nGa27DElgqgw== 32 uf6HbJjtryJOjSFqrkqkNQY9NjNQUPI+xck8Q8y4mko=\n"
		if got != want {
			t.Errorf("got %s", got)
		}
	}
}

func TestEncryptionInfoVersionsAndSize(t *testing.T) {
	standard := exampleStandardBytes(t)
	for _, version := range [][3]int{{2, 2, 1}, {3, 2, 1}, {4, 2, 1}, {1, 2, 0}, {5, 2, 0}, {3, 3, 0}, {4, 3, 0}, {1, 1, 0}, {4, 5, 0}} {
		info := append([]byte(nil), standard...)
		binary.LittleEndian.PutUint16(info, uint16(version[0]))
		binary.LittleEndian.PutUint16(info[2:], uint16(version[1]))
		want := map[int]string{0: "UNSUPPORTED", 1: "OK"}[version[2]]
		expectInfo(t, fmt.Sprint(version), infoCode(info), want)
	}
	for length := range 8 {
		expectInfo(t, fmt.Sprint("length ", length), infoCode(standard[:length]), "BAD_ZIP")
	}
	reserved := agileInfo(agileXML(infoParts{}))
	reserved[4] = 0
	expectInfo(t, "reserved", infoCode(reserved), "BAD_ZIP")
	padded := func(size int) []byte {
		base := agileInfo(agileXML(infoParts{}))
		return append(base, []byte("<!--"+strings.Repeat("x", size-len(base)-7)+"-->")...)
	}
	expectInfo(t, "65536", infoCode(padded(maxEncryptionInfoBytes)), "OK")
	expectInfo(t, "65537", infoCode(padded(maxEncryptionInfoBytes+1)), "LIMIT")
}

func TestStandardEncryptionFields(t *testing.T) {
	standard := exampleStandardBytes(t)
	changed := func(at int, value uint32) string {
		info := append([]byte(nil), standard...)
		binary.LittleEndian.PutUint32(info[at:], value)
		return infoCode(info)
	}
	salt := 12 + int(binary.LittleEndian.Uint32(standard[8:]))
	for _, check := range []struct {
		name  string
		at    int
		value uint32
		want  string
	}{
		{"header 0", 8, 0, "BAD_ZIP"}, {"header huge", 8, 0xffffffff, "BAD_ZIP"}, {"external", 12, 0x34, "UNSUPPORTED"}, {"no AES", 12, 4, "UNSUPPORTED"},
		{"no CryptoAPI", 12, 0x20, "UNSUPPORTED"}, {"algorithm", 20, 0x6801, "UNSUPPORTED"}, {"hash", 24, 0x800c, "UNSUPPORTED"}, {"key bits", 28, 192, "UNSUPPORTED"},
		{"salt size", salt, 17, "BAD_ZIP"}, {"hash size", salt + 36, 32, "BAD_ZIP"},
	} {
		expectInfo(t, check.name, changed(check.at, check.value), check.want)
	}
	expectInfo(t, "cut", infoCode(standard[:len(standard)-1]), "BAD_ZIP")
}

func TestAgileLimitsAndNames(t *testing.T) {
	for _, spin := range []struct{ value, want string }{{"0", "OK"}, {"1000000", "OK"}, {"1000001", "LIMIT"}, {strings.Repeat("9", 30000), "LIMIT"}, {"-1", "BAD_ZIP"}, {"1e3", "BAD_ZIP"}, {" 5", "BAD_ZIP"}, {"", "BAD_ZIP"}} {
		expectInfo(t, "spin "+spin.value[:min(len(spin.value), 10)], agileCode(infoParts{key: map[string]string{"spinCount": spin.value}}), spin.want)
	}
	_, err := parseEncryptionInfo(agileInfo(agileXML(infoParts{key: map[string]string{"spinCount": "5000000"}})))
	expectCode(t, err, CodeLimit, "The file asks for 5000000 key rounds. The limit is 1000000.")
	_, err = parseEncryptionInfo(agileInfo(agileXML(infoParts{keyData: map[string]string{"cipherAlgorithm": strings.Repeat("A", 5000)}})))
	expectCode(t, err, CodeUnsupported, `the encryption "`+strings.Repeat("A", 64)+`". The reader`)

	changes := []struct{ name, value, want string }{
		{"saltSize", "0", "BAD_ZIP"}, {"saltSize", "65", "UNSUPPORTED"}, {"saltSize", "17", "BAD_ZIP"}, {"blockSize", "15", "UNSUPPORTED"},
		{"keyBits", "0", "UNSUPPORTED"}, {"keyBits", "257", "UNSUPPORTED"}, {"cipherAlgorithm", "aes", "UNSUPPORTED"},
		{"cipherChaining", "ChainingModeCFB", "UNSUPPORTED"}, {"hashAlgorithm", "MD5", "UNSUPPORTED"}, {"hashSize", "63", "BAD_ZIP"},
	}
	for _, name := range []string{"saltSize", "blockSize", "keyBits", "hashSize", "cipherAlgorithm", "cipherChaining", "hashAlgorithm", "saltValue"} {
		changes = append(changes, struct{ name, value, want string }{name, "absent", "BAD_ZIP"})
	}
	for _, change := range changes {
		changed := map[string]string{change.name: change.value}
		expectInfo(t, "keyData "+change.name+" "+change.value, agileCode(infoParts{keyData: changed}), change.want)
		expectInfo(t, "key "+change.name+" "+change.value, agileCode(infoParts{key: changed}), change.want)
	}
	for _, name := range []string{"SHA1", "SHA-1", "SHA256", "SHA-256", "SHA384", "SHA-384", "SHA512", "SHA-512"} {
		algorithm, _ := officeHashOf(name)
		changed := map[string]string{"hashAlgorithm": name, "hashSize": fmt.Sprint(algorithm.new().Size())}
		expectInfo(t, name, agileCode(infoParts{keyData: changed, key: changed}), "OK")
	}
}

func TestAgileEncryptedValues(t *testing.T) {
	fields := []string{"encryptedHmacKey", "encryptedHmacValue", "encryptedVerifierHashInput", "encryptedVerifierHashValue", "encryptedKeyValue"}
	for index, name := range fields {
		values := map[string]string{testBase64(128): "OK", testBase64(112): "OK", "absent": "BAD_ZIP", "": "BAD_ZIP", "AAAAAAAAAAAAAAAAAAAAAA=*": "BAD_ZIP",
			"AAAA AAAAAAAAAAAAAAAA==": "BAD_ZIP", "AAAAAAAAAAAAAAAAAAAAAA": "BAD_ZIP"}
		for _, size := range []int{15, 17, 127, 129, 144, 30000} {
			values[testBase64(size)] = "BAD_ZIP"
		}
		for value, want := range values {
			changed := map[string]string{name: value}
			parts := infoParts{key: changed}
			if index < 2 {
				parts = infoParts{integrity: changed}
			}
			expectInfo(t, name+" "+value[:min(len(value), 30)], agileCode(parts), want)
		}
	}
	short := map[string]infoParts{
		"verifier input": {key: map[string]string{"saltSize": "17", "saltValue": testBase64(17)}},
		"verifier hash":  {key: map[string]string{"encryptedVerifierHashValue": testBase64(48)}},
		"key value":      {key: map[string]string{"encryptedKeyValue": testBase64(16)}},
		"HMAC key":       {integrity: map[string]string{"encryptedHmacKey": testBase64(48)}},
		"HMAC value":     {integrity: map[string]string{"encryptedHmacValue": testBase64(48)}},
	}
	for name, parts := range short {
		expectInfo(t, name, agileCode(parts), "BAD_ZIP")
	}
}

func TestAgileStructure(t *testing.T) {
	other := `<keyEncryptor uri="urn:other"><c:encryptedKey xmlns:c="urn:certificate" encryptedKeyValue="x"/></keyEncryptor>`
	for total, want := range map[int]string{15: "OK", 16: "OK", 17: "LIMIT"} {
		expectInfo(t, fmt.Sprint("encryptors ", total), agileCode(infoParts{encryptors: func(password string) string { return strings.Repeat(other, total-1) + password }}), want)
	}
	expectInfo(t, "other only", agileCode(infoParts{encryptors: func(string) string { return other }}), "UNSUPPORTED")
	expectInfo(t, "none", agileCode(infoParts{encryptors: func(string) string { return "" }}), "UNSUPPORTED")
	expectInfo(t, "two", agileCode(infoParts{encryptors: func(password string) string { return password + password }}), "BAD_ZIP")
	bodies := map[string]struct {
		make func(keyData, integrity, encryptor string) string
		want string
	}{
		"no integrity":   {func(k, _, _ string) string { return k }, "BAD_ZIP"},
		"no key data":    {func(_, i, _ string) string { return i }, "BAD_ZIP"},
		"two key data":   {func(k, i, _ string) string { return k + k + i }, "BAD_ZIP"},
		"two integrity":  {func(k, i, _ string) string { return k + i + i }, "BAD_ZIP"},
		"two encryptors": {func(k, i, _ string) string { return k + i + "<keyEncryptors/>" }, "BAD_ZIP"},
		"unknown":        {func(k, i, _ string) string { return k + i + "<unknown><keyData/><a>text</a></unknown>" }, "OK"},
	}
	for name, body := range bodies {
		expectInfo(t, name, agileCode(infoParts{elements: body.make}), body.want)
	}
	whole := agileXML(infoParts{})
	for name, text := range map[string]string{
		"doctype":     `<!DOCTYPE encryption [<!ENTITY a "b">]>` + whole,
		"other space": strings.Replace(whole, testEncryptionNamespace, "urn:other", 1),
		"empty":       "",
		"cut":         whole[:len(whole)-5],
		"deep":        strings.Repeat("<a>", 300),
		"second root": whole + "<encryption/>",
	} {
		expectInfo(t, name, infoCode(agileInfo(text)), "BAD_ZIP")
	}
}

func FuzzEncryptionInfo(f *testing.F) {
	f.Add(exampleStandardBytes(f))
	f.Add(agileInfo(exampleAgileInfo))
	f.Add(agileInfo(agileXML(infoParts{})))
	f.Fuzz(func(t *testing.T, info []byte) {
		parsed, err := parseEncryptionInfo(info)
		if err != nil {
			readCode(t, err)
			return
		}
		switch {
		case parsed.agile != nil:
			if parsed.agile.spinCount < 1000 {
				if _, err := unlockPackage(parsed, "a"); err != nil {
					readCode(t, err)
				}
			}
		case parsed.standard.keyBytes < 16 || len(parsed.standard.salt) != 16:
			t.Fatal("a standard result out of range")
		}
	})
}

func FuzzFilePass(f *testing.F) {
	for _, kind := range xlsKinds {
		body, _ := filePassBody(f, "a", kind)
		f.Add(body)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		pass, err := parseFilePass(body)
		if err == nil {
			if pass.keyBytes < 5 || pass.keyBytes > 16 || len(pass.salt) != 16 || len(pass.verifier) != 16 {
				t.Fatalf("out of range: %+v", pass)
			}
			_, err = unlockXls(pass, "a")
		}
		if err != nil {
			readCode(t, err)
		}
	})
}

func FuzzEncryptedXls(f *testing.F) {
	for _, kind := range xlsKinds {
		f.Add(buildEncryptedXls(f, oneCellSpec(), "a", kind, cfbOptions{}).file)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		workbook, err := readerOf(data, WithPassword("a"), WithMaxUncompressedBytes(1<<20))
		if err != nil {
			return
		}
		defer workbook.Close()
		for _, sheet := range workbook.Sheets() {
			for _, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index)}) {
				if err != nil {
					break
				}
			}
		}
	})
}
