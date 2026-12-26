package xlsx

import (
	"io"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

const commentHeapGrowth = 8 << 20

func TestCommentMemoryOf65536CommentsStaysFlat(t *testing.T) {
	skipUnderRace(t)
	directory := temporaryFolder(t)
	baseline := heapAfterCollection()
	writer, err := NewWriter(io.Discard, Options{TempDir: directory, ColumnWidths: []float64{0.1, 0.1, 0.1}})
	mustWrite(t, err)
	text := strings.Repeat("a note of some length ", 45)
	cells := make([]Cell, 16)
	rows := make([]Row, 256)
	highest := uint64(0)
	for batch := range maxComments / (len(rows) * len(cells)) {
		note := Comment(text+strconv.Itoa(batch)).WithAuthor("author "+strconv.Itoa(batch)).WithSize(1000, 1000)
		for index := range cells {
			cells[index] = commented(note, Int(int64(index)))
		}
		for index := range rows {
			rows[index] = Row{Cells: cells}
		}
		mustWrite(t, writer.WriteRows(rows))
		highest = max(highest, heapAfterCollection())
	}
	if writer.workbook.commentCount != maxComments {
		t.Fatalf("%d comments", writer.workbook.commentCount)
	}
	_, err = writer.Close()
	mustWrite(t, err)
	runtime.KeepAlive(writer)
	t.Logf("baseline %d, highest %d", baseline, highest)
	if highest > baseline+commentHeapGrowth {
		t.Fatalf("the live heap grew by %d bytes", highest-baseline)
	}
}

func TestCommentMemoryOfCommentsInOneTextInEachBlockStaysSmall(t *testing.T) {
	skipUnderRace(t)
	const count = 1000
	gap := strings.Repeat(" ", 64<<10)
	baseline := heapAfterCollection()
	notes := make([]CommentNote, count)
	for index := range notes {
		block := "the text of the note " + strconv.Itoa(index) + gap
		notes[index] = Comment(block[:25]).WithAuthor(block[:22])
	}
	kept := heapAfterCollection()
	runtime.KeepAlive(notes)
	if kept > baseline+commentHeapGrowth {
		t.Fatalf("the notes keep %d bytes", kept-baseline)
	}

	writer, err := NewWriter(io.Discard, Options{TempDir: temporaryFolder(t)})
	mustWrite(t, err)
	baseline = heapAfterCollection()
	highest := uint64(0)
	for index := range maxAuthorsPerSheet {
		block := `<tr><td data-comment="the text of the note ` + strconv.Itoa(index) + `" data-comment-author="the author of note ` + strconv.Itoa(index) + `">1</td></tr>` + gap
		mustWrite(t, writer.WriteHTML(strings.NewReader(block)))
		if index%128 == 127 {
			highest = max(highest, heapAfterCollection())
		}
	}
	_, err = writer.Close()
	mustWrite(t, err)
	if highest > baseline+commentHeapGrowth {
		t.Fatalf("the live heap grew by %d bytes", highest-baseline)
	}
}
