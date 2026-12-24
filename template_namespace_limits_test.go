package xlsx

import (
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"
)

func nestedNamespacePackage(t testing.TB, depth, declarations int) []byte {
	t.Helper()
	var declared strings.Builder
	for index := 0; index < declarations; index++ {
		declared.WriteString(` xmlns:p` + strconv.Itoa(index) + `="urn:z"`)
	}
	open := strings.Repeat(`<extLst`+declared.String()+`>`, depth)
	closing := strings.Repeat(`</extLst>`, depth)
	sheet := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + markerRowText + `</sheetData>` + open + closing + `</worksheet>`
	return singleSheetPackage(t, sheet)
}

func TestMoreThan1024NamespaceDeclarationsInOneElementIsLimit(t *testing.T) {
	_, err := tplOpen(t, nestedNamespacePackage(t, 1, 1025), TemplateOptions{})
	expectReadLimit(t, err, malformedPart+" has an element with more than 1024 namespace declarations")
	template, err := tplOpen(t, nestedNamespacePackage(t, 1, 1023), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}

func TestMoreThan1024NamespaceDeclarationsInScopeIsLimit(t *testing.T) {
	_, err := tplOpen(t, nestedNamespacePackage(t, 11, 100), TemplateOptions{})
	expectReadLimit(t, err, malformedPart+" has more than 1024 namespace declarations in scope")
	template, err := tplOpen(t, nestedNamespacePackage(t, 10, 102), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}

func TestSiblingElementsWithDeclarationsDoNotAddUp(t *testing.T) {
	var declared strings.Builder
	for index := 0; index < 1000; index++ {
		declared.WriteString(` xmlns:p` + strconv.Itoa(index) + `="urn:z"`)
	}
	sheet := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + markerRowText + `</sheetData>` + strings.Repeat(`<extLst`+declared.String()+`/>`, 5) + `</worksheet>`
	template, err := tplOpen(t, singleSheetPackage(t, sheet), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}

func TestFiftyNestedElementsWith20000DeclarationsStopFast(t *testing.T) {
	source := nestedNamespacePackage(t, 50, 20000)
	debug.SetGCPercent(100)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	started := processCPUTime()
	wall := time.Now()
	_, err := tplOpen(t, source, TemplateOptions{})
	cpu := processCPUTime() - started
	elapsed := time.Since(wall)
	runtime.ReadMemStats(&after)
	expectReadLimit(t, err, malformedPart+" has an element with more than 1024 namespace declarations")
	if cpu > 1500*time.Millisecond || elapsed > 1500*time.Millisecond {
		t.Errorf("%s of CPU, %s of wall time", cpu, elapsed)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	if allocated > 16<<20 {
		t.Errorf("%d MB allocated", allocated>>20)
	}
	t.Logf("input %d KB, %s of CPU, %d KB allocated", len(source)>>10, cpu, allocated>>10)
}

func TestSiblingElementsWithDeclarationsAndContentDoNotAddUp(t *testing.T) {
	var declared strings.Builder
	for index := 0; index < 1000; index++ {
		declared.WriteString(` xmlns:p` + strconv.Itoa(index) + `="urn:z"`)
	}
	sheet := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + markerRowText + `</sheetData>` + strings.Repeat(`<extLst`+declared.String()+`><ext uri="u"/></extLst>`, 5) + `</worksheet>`
	template, err := tplOpen(t, singleSheetPackage(t, sheet), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}

func strictTailPackage(t testing.TB, tail string) []byte {
	t.Helper()
	return singleSheetPackage(t, `<?xml version="1.0"?><worksheet xmlns="`+tplMainNS+`"><sheetData>`+markerRowText+`</sheetData><extLst>`+tail+`</extLst></worksheet>`)
}

func TestLongNamespaceAddressesInScopeAreLimit(t *testing.T) {
	nested := func(characters int) string {
		open, closing := "", ""
		for index := range 5 {
			number := strconv.Itoa(index)
			open += `<ext` + number + ` xmlns:p` + number + `="urn:` + strings.Repeat("a", characters) + `">`
			closing = `</ext` + number + `>` + closing
		}
		return open + closing
	}
	_, err := tplOpen(t, strictTailPackage(t, nested(230000)), TemplateOptions{})
	expectReadLimit(t, err, malformedPart+" has more than 1048576 characters of namespace declarations in scope")
	template, err := tplOpen(t, strictTailPackage(t, nested(200000)), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}

func TestElementNameLongerThan1024CharactersIsLimit(t *testing.T) {
	named := func(characters int) string {
		name := strings.Repeat("n", characters)
		return `<` + name + `></` + name + `>`
	}
	_, err := tplOpen(t, strictTailPackage(t, named(1025)), TemplateOptions{})
	expectReadLimit(t, err, malformedPart+" has an element name longer than 1024 characters")
	template, err := tplOpen(t, strictTailPackage(t, named(1024)), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}
