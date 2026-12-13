package xlsx

import (
	"strings"
	"testing"
)

func TestMergeListRoundTrip(t *testing.T) {
	var merges mergeList
	if err := merges.add(0, 0, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := merges.add(1048574, 16382, 1048575, 16383); err != nil {
		t.Fatal(err)
	}
	if merges.length() != 2 {
		t.Fatalf("length: want 2, got %d", merges.length())
	}
	for index, want := range []string{"A1:B2", "XFC1048575:XFD1048576"} {
		if got := string(merges.appendReference(nil, index)); got != want {
			t.Errorf("merge %d: want %s, got %s", index, want, got)
		}
	}
}

func TestMergeListCap(t *testing.T) {
	var merges mergeList
	for index := 0; index < maxMergesPerSheet; index++ {
		if err := merges.add(0, 0, 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	err := merges.add(0, 0, 1, 1)
	if err == nil || !strings.Contains(err.Error(), "has more than 1048576 merged cells") || !strings.Contains(err.Error(), "AddSheet") {
		t.Fatalf("want the merge limit error, got %v", err)
	}
	if merges.length() != maxMergesPerSheet {
		t.Fatalf("length after the error: %d", merges.length())
	}
}
