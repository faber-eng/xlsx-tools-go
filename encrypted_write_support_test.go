package xlsx

import (
	"bytes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"unicode/utf16"
)

const writtenPassword = "Zq9 unique \u00e4 \u20ac \U0001F511 password"

type writtenCompound struct {
	streams          map[string][]byte
	directoryEntries int
	fatSectors       int
	difatSectors     int
}

func parseWrittenCompound(t testing.TB, file []byte) writtenCompound {
	t.Helper()
	little := binary.LittleEndian
	if len(file) < 512 || len(file)%512 != 0 || string(file[:8]) != "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" {
		t.Fatalf("not a compound file of whole sectors: %d bytes", len(file))
	}
	sector := func(number uint32) []byte {
		if (int(number)+2)*512 > len(file) {
			t.Fatalf("sector %d is past the end", number)
		}
		return file[(int(number)+1)*512 : (int(number)+2)*512]
	}
	result := writtenCompound{streams: map[string][]byte{}, fatSectors: int(little.Uint32(file[44:])), difatSectors: int(little.Uint32(file[72:]))}
	var list []uint32
	for index := range 109 {
		if value := little.Uint32(file[76+index*4:]); value != 0xffffffff {
			list = append(list, value)
		}
	}
	difat := little.Uint32(file[68:])
	for range result.difatSectors {
		block := sector(difat)
		for index := range 127 {
			if value := little.Uint32(block[index*4:]); value != 0xffffffff {
				list = append(list, value)
			}
		}
		difat = little.Uint32(block[508:])
	}
	if difat != 0xfffffffe || len(list) != result.fatSectors {
		t.Fatalf("DIFAT ends with %x and names %d FAT sectors, want %d", difat, len(list), result.fatSectors)
	}
	var fat []uint32
	for _, number := range list {
		block := sector(number)
		for index := range 128 {
			fat = append(fat, little.Uint32(block[index*4:]))
		}
	}
	for index, value := range fat {
		isDIFAT, isFAT := index < result.difatSectors, slices.Contains(list, uint32(index))
		if isDIFAT != (value == 0xfffffffc) || isFAT != (value == 0xfffffffd) {
			t.Fatalf("FAT entry %d is %x", index, value)
		}
		if index >= len(file)/512-1 && value != 0xffffffff {
			t.Fatalf("FAT entry %d past the end is %x", index, value)
		}
	}
	chain := func(start uint32) []byte {
		var data []byte
		for at := start; at != 0xfffffffe; at = fat[at] {
			data = append(data, sector(at)...)
		}
		return data
	}
	directory := chain(little.Uint32(file[48:]))
	miniStream := chain(little.Uint32(directory[116:]))
	var miniFAT []uint32
	if start := little.Uint32(file[60:]); start != 0xfffffffe {
		block := chain(start)
		for index := 0; index < len(block); index += 4 {
			miniFAT = append(miniFAT, little.Uint32(block[index:]))
		}
	}
	var walk func(number uint32, prefix string)
	walk = func(number uint32, prefix string) {
		if number == 0xffffffff {
			return
		}
		entry := directory[int(number)*128 : int(number)*128+128]
		units := make([]uint16, int(little.Uint16(entry[64:]))/2-1)
		for index := range units {
			units[index] = little.Uint16(entry[index*2:])
		}
		name := prefix + string(utf16.Decode(units))
		result.directoryEntries++
		walk(little.Uint32(entry[68:]), prefix)
		walk(little.Uint32(entry[72:]), prefix)
		switch entry[66] {
		case 1:
			walk(little.Uint32(entry[76:]), name+"/")
		case 2:
			start, size := little.Uint32(entry[116:]), int(little.Uint32(entry[120:]))
			var data []byte
			if size >= 4096 {
				data = chain(start)
				if len(data) != (size+511)/512*512 {
					t.Fatalf("%q has a chain of %d bytes for %d", name, len(data), size)
				}
			} else {
				for at := start; at != 0xfffffffe; at = miniFAT[at] {
					data = append(data, miniStream[int(at)*64:int(at)*64+64]...)
				}
			}
			result.streams[name] = data[:size]
		}
	}
	walk(little.Uint32(directory[76:]), "")
	result.directoryEntries++
	return result
}

type writtenPlain struct {
	writtenCompound
	plain        []byte
	info         string
	keySalt      []byte
	passwordSalt []byte
	packageKey   []byte
}

func decryptWritten(t testing.TB, file []byte, password string) writtenPlain {
	t.Helper()
	result := writtenPlain{writtenCompound: parseWrittenCompound(t, file)}
	info := result.streams["EncryptionInfo"]
	if len(info) < 8 || !bytes.Equal(info[:8], []byte{4, 0, 4, 0, 0x40, 0, 0, 0}) {
		t.Fatalf("EncryptionInfo starts with %x", info[:min(8, len(info))])
	}
	result.info = string(info[8:])
	values := func(name string) [][]byte {
		var found [][]byte
		for _, match := range regexp.MustCompile(` `+name+`="([^"]*)"`).FindAllStringSubmatch(result.info, -1) {
			decoded, err := base64.StdEncoding.DecodeString(match[1])
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, decoded)
		}
		return found
	}
	salts := values("saltValue")
	result.keySalt, result.passwordSalt = salts[0], salts[1]
	last := testIterated(sha512.New, result.passwordSalt, password, 100000)
	open := func(key, iv, data []byte) []byte {
		plain := make([]byte, len(data))
		cipher.NewCBCDecrypter(testBlock(t, key), iv).CryptBlocks(plain, data)
		return plain
	}
	sealed := func(name string, block []byte) []byte {
		return open(testDigest(sha512.New, last, block)[:32], result.passwordSalt, values(name)[0])
	}
	verifier := sealed("encryptedVerifierHashInput", verifierInputBlock)
	if !bytes.Equal(testDigest(sha512.New, verifier), sealed("encryptedVerifierHashValue", verifierHashBlock)) {
		t.Fatal("the password does not open the verifier")
	}
	result.packageKey = sealed("encryptedKeyValue", keyValueBlock)
	stream := result.streams["EncryptedPackage"]
	integrity := func(name string, block []byte) []byte {
		return open(result.packageKey, testDigest(sha512.New, result.keySalt, block)[:16], values(name)[0])
	}
	mac := hmac.New(sha512.New, integrity("encryptedHmacKey", hmacKeyBlock))
	mac.Write(stream)
	if !hmac.Equal(mac.Sum(nil), integrity("encryptedHmacValue", hmacValueBlock)) {
		t.Fatal("the HMAC differs")
	}
	size := int(binary.LittleEndian.Uint64(stream))
	for segment := 0; segment*4096 < len(stream)-8; segment++ {
		iv := testDigest(sha512.New, result.keySalt, testLE32(uint32(segment)))[:16]
		result.plain = append(result.plain, open(result.packageKey, iv, stream[8+segment*4096:min(len(stream), 8+segment*4096+4096)])...)
	}
	if size > len(result.plain) || len(result.plain)-size > 15 {
		t.Fatalf("the size is %d, and the stream has %d bytes", size, len(result.plain))
	}
	result.plain = result.plain[:size]
	return result
}

func gradient(length int) []byte {
	data := make([]byte, length)
	for index := range data {
		data[index] = byte(index*31 + index>>8)
	}
	return data
}

func sealedBytes(t testing.TB, plain []byte, chunkBytes int, options Options) []byte {
	t.Helper()
	if options.Password == "" {
		options.Password = writtenPassword
	}
	sink, err := sinkFor(options)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	sink.wrap(&output)
	for at := 0; at < len(plain); at += chunkBytes {
		if _, err := sink.Write(plain[at:min(len(plain), at+chunkBytes)]); err != nil {
			t.Fatal(err)
		}
	}
	if err := sink.seal(nil); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func temporaryFolder(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, directory)
	}
	return directory
}

func filesUnder(t testing.TB, folder string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		if entry.IsDir() {
			for name, content := range filesUnder(t, path) {
				files[name] = content
			}
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = content
	}
	return files
}

func expectEmptyFolder(t testing.TB, folder string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		t.Errorf("%s stays in the folder", entry.Name())
	}
}

func textRowsOf(t testing.TB, data []byte, password string, sheet int) [][]string {
	t.Helper()
	var options []OpenOption
	if password != "" {
		options = append(options, WithPassword(password))
	}
	var rows [][]string
	for _, values := range valuesOf(t, data, sheet, options...) {
		var row []string
		for _, value := range values {
			if text, ok := value.AsText(); ok {
				row = append(row, text)
			} else if number, ok := value.AsNumber(); ok {
				row = append(row, strconv.FormatFloat(number, 'f', -1, 64))
			} else {
				row = append(row, "")
			}
		}
		rows = append(rows, row)
	}
	return rows
}
