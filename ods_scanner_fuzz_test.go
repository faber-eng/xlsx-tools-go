package xlsx

import (
	"strings"
	"testing"
)

func FuzzODSScanner(f *testing.F) {
	for _, piece := range probePieces {
		f.Add(piece, 3)
		f.Add("<x>"+piece+"</x>", 7)
	}
	f.Add(strings.Join(probePieces, ""), 2)
	f.Fuzz(func(t *testing.T, inner string, size int) {
		if len(inner) > 2048 {
			return
		}
		xml := `<a ` + probeDeclared + `><x>` + inner + `</x><end/></a>`
		checkSkipAgainstParser(t, xml, []int{1, 1 + int(uint(size)%64), len(xml)})
	})
}
