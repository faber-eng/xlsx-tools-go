package xlsx

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

var csvFuzzEncodings = []string{
	"", "latin1", "utf16le", "utf-16be", "shift_jis", "euc-jp", "gbk", "gb18030", "big5", "euc-kr", "windows-1251", "iso-8859-2", "koi8-r", "utf-8",
}

func exerciseCSV(t *testing.T, data []byte, choice uint8) {
	t.Helper()
	watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
	defer watchdog.Stop()
	started := time.Now()
	options := CSVToXlsxOptions{Encoding: csvFuzzEncodings[int(choice)%len(csvFuzzEncodings)]}
	if _, err := CSVToXlsx(strings.NewReader(string(data)), io.Discard, options); err != nil {
		var converted *ConvertError
		if !errors.As(err, &converted) {
			t.Fatalf("%v is not a ConvertError", err)
		}
	}
	if elapsed := time.Since(started); elapsed > fuzzTimeLimit {
		t.Fatalf("took %v for %d bytes", elapsed, len(data))
	}
}

func FuzzCSVToXlsx(f *testing.F) {
	f.Add([]byte("a,b\n1,2\n"), uint8(0))
	f.Add([]byte("\xef\xbb\xbfa;b\n1;2\n"), uint8(1))
	f.Add([]byte("\xff\xfea\x00,\x00b\x00\n\x00"), uint8(0))
	f.Add([]byte("\xfe\xff\x00a\x00,\x00b\x00\n"), uint8(0))
	f.Add([]byte("\x00a\x00,\x00b\x00\n\xd8"), uint8(3))
	f.Add([]byte("a,b\n\x93\xfa\x96\x7b,\xb1\n\x81"), uint8(4))
	f.Add([]byte("a,b\n\xc6\xfc\xcb\xdc,\x8f\xb0\xa1\n\x8f"), uint8(5))
	f.Add([]byte("a,b\n\xd6\xd0,\x80\n"), uint8(6))
	f.Add([]byte("a,b\n\x81\x30\x81\x30,\x90\x30\x81\x30\n\x81\x30\x81"), uint8(7))
	f.Add([]byte("a,b\n\xa4\xa4,\x87\x40\n\xa4"), uint8(8))
	f.Add([]byte("a,b\n\xc7\xd1,\x81\x41\n\xc7"), uint8(9))
	f.Add([]byte("a,b\n\xcf\xf0\xe8,\xff\n"), uint8(10))
	f.Add([]byte("a,b\n\xa3\xf3,\xbc\n"), uint8(11))
	f.Add([]byte("\"\xc7\xd1\n\xb1\xdb\",1\n"), uint8(9))
	f.Fuzz(func(t *testing.T, data []byte, choice uint8) {
		if len(data) > fuzzInputLimit {
			t.Skip()
		}
		exerciseCSV(t, data, choice)
	})
}
