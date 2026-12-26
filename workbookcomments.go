package xlsx

import (
	"fmt"
	"io"
	"strconv"
)

const (
	commentsContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.comments+xml"
	vmlContentDefault   = `<Default Extension="vml" ContentType="application/vnd.openxmlformats-officedocument.vmlDrawing"/>`
	legacyElement       = `<legacyDrawing r:id="rId2"/>`
)

func (w *workbook) commentsOf(sheet *openSheet) *commentSheet {
	if sheet.comments == nil {
		id := strconv.Itoa(sheet.record.sheetID)
		sheet.comments = &commentSheet{
			list:            w.newSpool("comments-"+id+".tmp", "comments"),
			shapes:          w.newSpool("shapes-"+id+".tmp", "comments"),
			firstShapeBlock: w.nextShapeBlock,
		}
	}
	return sheet.comments
}

func (w *workbook) newSpool(name, content string) textSpool {
	return textSpool{workDirectory: w.drawingDirectory, assertActive: w.assertDrawingsActive, name: name, content: content, cipher: w.spoolCipher()}
}

func (w *workbook) addComment(note *resolvedNote, rowIndex, columnIndex int) error {
	if w.commentCount >= maxComments {
		return newWorkbookLimitError(fmt.Sprintf("A workbook can have %d comments at most.", maxComments))
	}
	if note.units > maxCommentUnits-w.commentUnits {
		return newWorkbookLimitError(fmt.Sprintf("The texts of all comments of a workbook can have %d UTF-16 units at most.", maxCommentUnits))
	}
	sheet := w.sheet
	comments := w.commentsOf(sheet)
	if !sheet.record.hasComments {
		sheet.record.hasComments = true
		w.commentSheets++
		if sheet.drawing != nil {
			w.sharedRelationships++
		}
		if err := w.checkCommentEntryBudget(); err != nil {
			return err
		}
	}
	if err := comments.add(note, rowIndex, columnIndex, sheet.widths); err != nil {
		return err
	}
	w.commentCount++
	w.commentUnits += note.units
	return nil
}

func (w *workbook) checkCommentEntryBudget() error {
	entries := w.entryCount(w.mediaCount(), 0)
	if entries <= maxZipEntries {
		return nil
	}
	return newWorkbookLimitError(fmt.Sprintf("The workbook would have %d zip entries. The limit is %d, so that the reader can open the file. Use comments on fewer sheets, or use fewer sheets, images or charts.", entries, maxZipEntries))
}

func (w *workbook) finishComments(sheet *openSheet) error {
	comments := sheet.comments
	if err := comments.finish(); err != nil {
		return err
	}
	if comments.count > 0 {
		w.append(legacyElement)
		w.nextShapeBlock = comments.nextShapeBlock()
	}
	return nil
}

func (w *workbook) writeComments(record *sheetRecord, comments *commentSheet) error {
	id := strconv.Itoa(record.sheetID)
	if err := w.writeCommentPart("xl/comments"+id+".xml", comments.writeComments); err != nil {
		return err
	}
	if err := w.writeCommentPart("xl/drawings/vmlDrawing"+id+".vml", comments.writeShapes); err != nil {
		return err
	}
	if record.drawingNumber != 0 {
		return nil
	}
	return w.addSheetRelationships(record)
}

func (w *workbook) writeCommentPart(path string, write func(output io.Writer) error) error {
	entry, err := w.createEntry(path, true)
	if err != nil {
		return err
	}
	return write(entry)
}

func (w *workbook) addSheetRelationships(record *sheetRecord) error {
	commentsNumber := 0
	if record.hasComments {
		commentsNumber = record.sheetID
	}
	return w.addPart("xl/worksheets/_rels/sheet"+strconv.Itoa(record.sheetID)+".xml.rels", []byte(sheetRelationshipsXML(record.drawingNumber, commentsNumber)))
}
