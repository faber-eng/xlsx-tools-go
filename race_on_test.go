//go:build race

package xlsx

import "testing"

func skipUnderRace(t *testing.T) {
	t.Skip("heavy hostile and memory test: the CI step without -race runs it")
}
