package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type protectionFixture struct {
	File         string         `json:"file"`
	OpenPassword string         `json:"openPassword,omitempty"`
	Password     string         `json:"password,omitempty"`
	Properties   map[string]any `json:"properties"`
	Locked       []string       `json:"locked"`
	Unlocked     []string       `json:"unlocked"`
	Sort         *bool          `json:"sort,omitempty"`
}

func protectionProperties(protection SheetProtection, extra ...any) map[string]any {
	properties := map[string]any{
		"ProtectContents":          true,
		"AllowFormattingCells":     protection.AllowFormatCells,
		"AllowFormattingColumns":   protection.AllowFormatColumns,
		"AllowFormattingRows":      protection.AllowFormatRows,
		"AllowInsertingColumns":    protection.AllowInsertColumns,
		"AllowInsertingRows":       protection.AllowInsertRows,
		"AllowInsertingHyperlinks": protection.AllowInsertHyperlinks,
		"AllowDeletingColumns":     protection.AllowDeleteColumns,
		"AllowDeletingRows":        protection.AllowDeleteRows,
		"AllowSorting":             protection.AllowSort,
		"AllowFiltering":           protection.AllowAutoFilter,
		"AllowUsingPivotTables":    protection.AllowPivotTables,
		"ProtectDrawingObjects":    !protection.AllowEditObjects,
		"ProtectScenarios":         !protection.AllowEditScenarios,
	}
	for index := 0; index < len(extra); index += 2 {
		properties[extra[index].(string)] = extra[index+1]
	}
	return properties
}

func protectionTable(writer *Writer) error {
	objects := []map[string]any{{"name": "b", "amount": 2}, {"name": "c", "amount": 3}, {"name": "a", "amount": 1}}
	return writer.WriteObjects(objects, ObjectColumn{Key: "name"}, ObjectColumn{Key: "amount"})
}

func unlockedSheet(writer *Writer) error {
	open := Style{Locked: LockOff}
	text := func(value string) Cell { return Cell{Value: Text(value)} }
	header := []Row{{Cells: []Cell{text("name"), {Value: Text("amount"), Type: TypeNumber, Style: Style{NumberFormat: "#,##0.00"}}, text("note"), text("x")}}}
	rows := []Row{
		{Cells: []Cell{text("a"), {Value: Number(1)}, text("n")}},
		{Cells: []Cell{text("b"), {Value: Number(2)}, {Value: Text("free"), Style: open}}},
	}
	chunk := `<tr><td>c</td><td data-locked="true">3</td></tr><tr data-locked="false"><td>d</td><td>4</td><td>e</td><td data-locked="true">f</td></tr>` +
		`<tr><td colspan="3" data-locked="false">wide</td></tr>`
	for _, step := range []func() error{
		func() error { return writer.WriteHeaderRows(header) },
		func() error { return writer.WriteRows(rows) },
		func() error { return writer.WriteChunk(chunk) },
		func() error { return writer.AddImage(ImageBytes(colorPNG(30, 20, 40, 90, 200)), "F2") },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func sortRange(lock Lock) func(*Writer) error {
	return func(writer *Writer) error {
		var rows []Row
		for _, pair := range []struct {
			number float64
			text   string
		}{{3, "c"}, {1, "a"}, {2, "b"}} {
			style := Style{Locked: lock}
			rows = append(rows, Row{Cells: []Cell{{Value: Number(pair.number), Style: style}, {Value: Text(pair.text), Style: style}}})
		}
		return writer.WriteRows(rows)
	}
}

func TestWriteProtectionFixturesForExcel(t *testing.T) {
	folder := os.Getenv("XLSX_PROTECTION_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_PROTECTION_FIXTURES to write files to open in Excel")
	}
	folder, err := filepath.Abs(folder)
	mustWrite(t, err)
	mustWrite(t, os.MkdirAll(folder, 0o755))
	var fixtures []protectionFixture
	record := func(fixture protectionFixture) string {
		fixture.File = filepath.Join(folder, fixture.File)
		if fixture.Locked == nil {
			fixture.Locked = []string{}
		}
		if fixture.Unlocked == nil {
			fixture.Unlocked = []string{}
		}
		fixtures = append(fixtures, fixture)
		return fixture.File
	}
	write := func(options Options, fixture protectionFixture, fill func(*Writer) error) {
		writer, err := CreateFile(record(fixture), options)
		mustWrite(t, closeWriter(writer, err, fill))
	}
	const password = "edit 123"
	const unicodePassword = "p\u00e4ssw\u00f6rd \u20ac \u00df"
	table := []string{"A2"}

	write(Options{Protection: &SheetProtection{}}, protectionFixture{File: "no-password.xlsx", Properties: protectionProperties(SheetProtection{}, "EnableSelection", 0), Locked: []string{"A2", "B2"}}, protectionTable)
	write(Options{Protection: &SheetProtection{Password: unicodePassword}}, protectionFixture{File: "password.xlsx", Password: unicodePassword, Properties: protectionProperties(SheetProtection{}), Locked: table}, protectionTable)
	write(Options{Password: "open 123", Protection: &SheetProtection{Password: password}}, protectionFixture{File: "both-passwords.xlsx", OpenPassword: "open 123", Password: password, Properties: protectionProperties(SheetProtection{}), Locked: table}, protectionTable)

	actions := map[string]SheetProtection{
		"formatCells": {AllowFormatCells: true}, "formatColumns": {AllowFormatColumns: true}, "formatRows": {AllowFormatRows: true},
		"insertColumns": {AllowInsertColumns: true}, "insertRows": {AllowInsertRows: true}, "insertHyperlinks": {AllowInsertHyperlinks: true},
		"deleteColumns": {AllowDeleteColumns: true}, "deleteRows": {AllowDeleteRows: true}, "sort": {AllowSort: true},
		"autoFilter": {AllowAutoFilter: true}, "pivotTables": {AllowPivotTables: true}, "editObjects": {AllowEditObjects: true},
		"editScenarios": {AllowEditScenarios: true},
	}
	for name, protection := range actions {
		protection.Password = password
		write(Options{Protection: &protection}, protectionFixture{File: "allow-" + name + ".xlsx", Password: password, Properties: protectionProperties(protection), Locked: table}, protectionTable)
	}
	write(Options{Protection: &SheetProtection{DenySelectLockedCells: true}}, protectionFixture{File: "deny-selectLockedCells.xlsx", Properties: protectionProperties(SheetProtection{}, "EnableSelection", 1), Locked: table}, protectionTable)
	write(Options{Protection: &SheetProtection{DenySelectLockedCells: true, DenySelectUnlockedCells: true}}, protectionFixture{File: "deny-both-selects.xlsx", Properties: protectionProperties(SheetProtection{}, "EnableSelection", -4142), Locked: table}, protectionTable)

	write(Options{Protection: &SheetProtection{Password: password}, Columns: []Column{{}, {Locked: LockOff, Width: 14}}}, protectionFixture{
		File: "unlocked.xlsx", Password: password, Properties: protectionProperties(SheetProtection{}),
		Locked:   []string{"A1", "A2", "C2", "A4", "D5"},
		Unlocked: []string{"B1", "B2", "B3", "C3", "A5", "B5", "C5", "A6", "B6", "C6"},
	}, unlockedSheet)

	yes, no := true, false
	sorting := SheetProtection{AllowSort: true}
	write(Options{Protection: &sorting}, protectionFixture{File: "sort-locked.xlsx", Properties: protectionProperties(sorting), Locked: []string{"A1"}, Sort: &no}, sortRange(LockOn))
	write(Options{Protection: &sorting}, protectionFixture{File: "sort-unlocked.xlsx", Properties: protectionProperties(sorting), Unlocked: []string{"A1"}, Sort: &yes}, sortRange(LockOff))
	write(Options{Protection: &SheetProtection{}}, protectionFixture{File: "sort-unlocked-without-allow.xlsx", Properties: protectionProperties(SheetProtection{}), Unlocked: []string{"A1"}, Sort: &no}, sortRange(LockOff))

	for name, allowed := range map[string]bool{"filter-allowed.xlsx": true, "filter-denied.xlsx": false} {
		protection := SheetProtection{AllowAutoFilter: allowed}
		write(Options{Protection: &protection, AutoFilter: true}, protectionFixture{File: name, Properties: protectionProperties(protection), Locked: table}, protectionTable)
	}

	source := writtenWorkbook(t, Options{Protection: &SheetProtection{Password: password}}, func(writer *Writer) error {
		return writer.WriteRows([]Row{
			{Cells: []Cell{{Value: Text("date")}, {Value: Text("fixed")}}},
			{Cells: []Cell{{Value: Text("{{date}}"), Type: TypeText, Style: Style{Locked: LockOff}}, {Value: Text("x")}}},
		})
	})
	filled, err := os.Create(record(protectionFixture{File: "template.xlsx", Password: password, Properties: protectionProperties(SheetProtection{}), Locked: []string{"B1"}, Unlocked: []string{"A2", "A3"}}))
	mustWrite(t, err)
	defer filled.Close()
	writer, err := openedTemplate(t, source).NewWriter(filled, TemplateWriterOptions{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"date": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, {"date": time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}}))
	_, err = writer.Close()
	mustWrite(t, err)

	manifest, err := json.MarshalIndent(fixtures, "", "  ")
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), manifest, 0o644))
}
