//go:build !race

package xlsx

import "testing"

func skipUnderRace(*testing.T) {}
