package xlsx

import (
	"bytes"
	"sync"
	"testing"
)

func TestSeveralGoroutinesReadOneXlsWorkbook(t *testing.T) {
	sheets := make([]xlsSheetSpec, 6)
	for index := range sheets {
		sheets[index] = xlsSheetSpec{name: streamName("S", index), records: xlsNumberRows(2000 + index)}
	}
	for _, options := range []cfbOptions{{}, {hasMinimum: true}, {interleaveSectors: true}} {
		file := buildXls(xlsSpec{sheets: sheets, sst: sstRecords(sstStrings("a", "b"), sstOptions{})}, options)
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		for worker := 0; worker < 8; worker++ {
			group.Add(1)
			go func() {
				defer group.Done()
				for index := range sheets {
					count := 0
					for _, rowErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index), BlankRows: worker%2 == 0}) {
						if rowErr != nil {
							t.Error(rowErr)
							return
						}
						count++
					}
					if count < 2000 {
						t.Errorf("sheet %d gave %d rows", index, count)
					}
				}
			}()
		}
		group.Wait()
		if err := workbook.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
