package xlsx

import "testing"

func TestTemplateOpenDefaultsApplyUnlessTheCallerSetsLimits(t *testing.T) {
	limits, err := resolveTemplateOpenOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !limits.hasMaxSource || limits.maxSource != 64<<20 {
		t.Fatalf("source limit %d", limits.maxSource)
	}
	if limits.inflate == nil || limits.inflate.limit != 256<<20 || limits.reads == nil || limits.reads.limit != 256<<20 {
		t.Fatal("inflate limit is not 256 MiB")
	}
	limits, err = resolveTemplateOpenOptions([]OpenOption{WithMaxSourceBytes(10), WithMaxUncompressedBytes(20)})
	if err != nil {
		t.Fatal(err)
	}
	if limits.maxSource != 10 || limits.inflate.limit != 20 {
		t.Fatalf("caller limits lost: %d %d", limits.maxSource, limits.inflate.limit)
	}
	limits, err = resolveTemplateOpenOptions([]OpenOption{WithMaxSourceBytes(0)})
	if err != nil || limits.maxSource != 0 || limits.inflate.limit != 256<<20 {
		t.Fatalf("zero source limit: %v %d", err, limits.maxSource)
	}
}

func TestTemplateAreaRefs(t *testing.T) {
	if !(TemplateOptions{}).Area.isZero() {
		t.Fatal("zero ref is not zero")
	}
	table := TableArea("Sales")
	if table.isZero() || !table.isTable() || table.table != "Sales" {
		t.Fatal("table ref")
	}
	cell := CellArea("Data", "A5")
	if cell.isZero() || cell.isTable() || cell.sheet != "Data" || cell.cell != "A5" {
		t.Fatal("cell ref")
	}
}
