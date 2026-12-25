package xlsx

import (
	"archive/zip"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	maxZip32Bytes      = 0xFFFFFFFF
	zipEndRecordBytes  = 22
	zipDirectoryEntry  = 46
	fixedEntryCount    = 5
	zipDefaultLevel    = 5
	pixelsPerCharacter = 7

	drawingDirectoryPattern = "xlsx-tools-drawings-*"
)

type zipCounter struct {
	target   io.Writer
	written  int64
	limit    int64
	reserved *int64
	ending   bool
	failure  error
}

func (c *zipCounter) Write(chunk []byte) (int, error) {
	if c.failure != nil {
		return 0, c.failure
	}
	reserved := *c.reserved
	if c.ending {
		reserved = 0
	}
	if c.written+int64(len(chunk))+reserved > c.limit {
		c.failure = zipLimitError(c.limit)
		return 0, c.failure
	}
	written, err := c.target.Write(chunk)
	c.written += int64(written)
	return written, err
}

func zipLimitError(limit int64) error {
	return newWorkbookLimitError(fmt.Sprintf("The .xlsx file would be more than %d bytes. A zip file without Zip64 cannot be bigger. Write fewer rows, fewer images or use more files.", limit))
}

type entryWriter struct {
	target io.Writer
	name   string
	size   int64
	limit  int64
}

func (e *entryWriter) Write(chunk []byte) (int, error) {
	if e.size+int64(len(chunk)) > e.limit {
		return 0, newWorkbookLimitError(fmt.Sprintf("The zip entry %q is more than %d bytes. A zip file without Zip64 cannot hold it.", e.name, e.limit))
	}
	written, err := e.target.Write(chunk)
	e.size += int64(written)
	return written, err
}

type flateCache struct {
	level int
	idle  *flate.Writer
}

type reusableFlate struct {
	*flate.Writer
	cache *flateCache
}

func (r *reusableFlate) Close() error {
	err := r.Writer.Close()
	r.cache.idle = r.Writer
	return err
}

func (c *flateCache) acquire(output io.Writer) (io.WriteCloser, error) {
	if c.idle != nil {
		writer := c.idle
		c.idle = nil
		writer.Reset(output)
		return &reusableFlate{Writer: writer, cache: c}, nil
	}
	writer, err := flate.NewWriter(output, c.level)
	if err != nil {
		return nil, err
	}
	return &reusableFlate{Writer: writer, cache: c}, nil
}

func (w *workbook) compress(output io.Writer) (io.WriteCloser, error) {
	if w.fast {
		return w.fastFlate.acquire(output)
	}
	return w.normalFlate.acquire(output)
}

func (w *workbook) createEntry(name string, fast bool) (io.Writer, error) {
	fast = fast || w.options.compression == CompressionFast
	w.directory += int64(zipDirectoryEntry + len(name))
	if w.counter.written+w.directory > w.counter.limit {
		return nil, zipLimitError(w.counter.limit)
	}
	if fast && !w.fastEnabled {
		w.fastEnabled = true
		w.archive.RegisterCompressor(zip.Deflate, w.compress)
	}
	w.fast = fast
	raw, err := w.archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return nil, err
	}
	return &entryWriter{target: raw, name: name, limit: w.entryLimit}, nil
}

func (w *workbook) spoolCipher() *spoolCipher {
	if w.sealed == nil {
		return nil
	}
	return w.sealed.files
}

func (w *workbook) imageStore() (*imageStore, error) {
	if err := w.assertOpen(); err != nil {
		return nil, err
	}
	if w.images == nil {
		w.images = newImageStore(w.options.images, w.checkEntryBudget)
		w.images.cipher = w.spoolCipher()
		w.images.stopRequest = w.stopRequest
	}
	return w.images, nil
}

func (w *workbook) entryCount(mediaCount, extraCharts int) int {
	pending := 0
	if w.sheet != nil && w.sheet.drawing == nil {
		pending = 1
	}
	shared := w.sharedRelationships
	if pending == 1 && w.sheet.record.hasComments {
		shared++
	}
	return fixedEntryCount + len(w.tabs) + 3*(w.drawingSheets+pending) + mediaCount + w.chartCount + extraCharts + 3*w.commentSheets - shared
}

func (w *workbook) mediaCount() int {
	if w.images == nil {
		return 0
	}
	return w.images.count()
}

func (w *workbook) checkSheetEntryBudget() error {
	entries := w.entryCount(w.mediaCount(), 0)
	if entries <= maxZipEntries {
		return nil
	}
	if count := w.mediaCount(); count > 0 {
		return w.checkEntryBudget(count)
	}
	return newWorkbookLimitError(fmt.Sprintf("The workbook would have %d zip entries. The limit is %d, so that the reader can open the file. Use fewer sheets or fewer charts.", entries, maxZipEntries))
}

func (w *workbook) checkEntryBudget(mediaCount int) error {
	entries := w.entryCount(mediaCount, 0)
	if entries > maxZipEntries {
		return newImageError(CodeTooManyEntries, fmt.Sprintf("The workbook would have %d zip entries. The limit is %d, so that the reader can open the file. Use fewer different images or fewer sheets.", entries, maxZipEntries), nil)
	}
	return nil
}

func (w *workbook) drawingOf(sheet *openSheet) (*drawingSheet, error) {
	if sheet.drawing != nil {
		return sheet.drawing, nil
	}
	if err := w.assertOpen(); err != nil {
		return nil, err
	}
	w.drawingSheets++
	if sheet.record.hasComments {
		w.sharedRelationships++
	}
	sheet.drawing = &drawingSheet{textSpool: w.newSpool("anchors-"+strconv.Itoa(sheet.record.sheetID)+".tmp", "anchors"), imageIDs: make(map[int]int)}
	if err := w.checkEntryBudget(w.mediaCount()); err != nil {
		return nil, err
	}
	return sheet.drawing, nil
}

func (w *workbook) drawingDirectory() (string, error) {
	w.drawingMu.Lock()
	defer w.drawingMu.Unlock()
	if w.drawingsStopped {
		return "", errWriterClosed
	}
	if w.drawingFolder == "" {
		folder, err := os.MkdirTemp(w.options.images.tempDir, drawingDirectoryPattern)
		if err != nil {
			return "", fmt.Errorf("xlsx: cannot make the temporary folder of the drawings: %w", err)
		}
		w.drawingFolder = folder
	}
	return w.drawingFolder, nil
}

func (w *workbook) assertDrawingsActive() error {
	w.drawingMu.Lock()
	defer w.drawingMu.Unlock()
	if w.drawingsStopped {
		return errWriterClosed
	}
	return nil
}

func (w *workbook) stopDrawings() {
	w.drawingMu.Lock()
	w.drawingsStopped = true
	w.drawingMu.Unlock()
}

func (w *workbook) mediaName(media int) string {
	return "image" + strconv.Itoa(media+1) + "." + w.images.media[media].kind.extension()
}

func (w *workbook) writeDrawing(record *sheetRecord, drawing *drawingSheet) error {
	w.drawingCount++
	number := w.drawingCount
	record.drawingNumber = number
	entry, err := w.createEntry("xl/drawings/drawing"+strconv.Itoa(number)+".xml", true)
	if err != nil {
		return err
	}
	if err := drawing.writeTo(entry, drawingHeader, drawingFooter); err != nil {
		return err
	}
	if err := w.addSheetRelationships(record); err != nil {
		return err
	}
	return w.addPart("xl/drawings/_rels/drawing"+strconv.Itoa(number)+".xml.rels", []byte(drawing.relationshipsXML(w.mediaName)))
}

func (w *workbook) writeMedia() ([]imageType, error) {
	store := w.images
	if store == nil || store.count() == 0 {
		return nil, nil
	}
	var types []imageType
	block := make([]byte, imageBlockSize)
	for media := range store.count() {
		kind := store.media[media].kind
		if !slices.Contains(types, kind) {
			types = append(types, kind)
		}
		entry, err := w.createEntry("xl/media/"+w.mediaName(media), true)
		if err != nil {
			return nil, err
		}
		length := store.media[media].length
		var offset int64
		for offset < length {
			if err := store.assertActive(); err != nil {
				return nil, err
			}
			read, err := store.readBlock(media, offset, block)
			if err != nil {
				return nil, err
			}
			if read == 0 {
				return nil, errors.New("xlsx: the temporary file of the images is shorter than expected")
			}
			offset += int64(read)
			if _, err := entry.Write(block[:read]); err != nil {
				return nil, err
			}
		}
	}
	slices.SortFunc(types, func(a, b imageType) int { return strings.Compare(a.extension(), b.extension()) })
	return types, nil
}

func (w *workbook) disposeImages() error {
	var drawingErr, commentErr, storeErr, folderErr error
	w.stopDrawings()
	if w.sheet != nil && w.sheet.drawing != nil {
		drawingErr = w.sheet.drawing.close()
	}
	if w.sheet != nil && w.sheet.comments != nil {
		commentErr = w.sheet.comments.close()
	}
	if w.images != nil {
		storeErr = w.images.dispose()
	}
	w.drawingMu.Lock()
	folder := w.drawingFolder
	w.drawingFolder = ""
	w.drawingMu.Unlock()
	if folder != "" {
		folderErr = os.RemoveAll(folder)
	}
	return errors.Join(drawingErr, commentErr, storeErr, folderErr)
}

func (w *workbook) placeImage(media int, size pixelSize, alt string, column, row, offsetX, offsetY int) error {
	sheet, err := w.openSheetForWrite()
	if err != nil {
		return err
	}
	drawing, err := w.drawingOf(sheet)
	if err != nil {
		return err
	}
	x, y := anchorOffsets(sheet, column, offsetX, offsetY)
	drawing.pending = appendFixedAnchor(drawing.pending, drawing.nextShapeID(), drawing.relationshipID(media), alt, column, row, x, y, size)
	return drawing.flushWhenFull()
}

func anchorOffsets(sheet *openSheet, column, offsetX, offsetY int) (int, int) {
	cellWidth := columnPixels(MaxColumnWidth)
	switch {
	case sheet.fixedWidths != nil:
		cellWidth = columnPixels(widthAt(sheet.fixedWidths, column))
	case !sheet.sampling:
		cellWidth = columnPixels(widthAt(sheet.widths, column))
	}
	cellHeight := rowPixels(maxRowHeight)
	return min(offsetX, max(0, cellWidth-1)), min(offsetY, max(0, cellHeight-1))
}

func rowHasPlacedImages(cells []gridCell) bool {
	for index := range cells {
		if cells[index].image != nil {
			return true
		}
	}
	return false
}

func (w *workbook) imageRowHeight(sheet *openSheet, cells []gridCell) float64 {
	height := 0.0
	for columnIndex := range cells {
		image := cells[columnIndex].image
		if image == nil {
			continue
		}
		boxWidth := max(1, spanPixels(sheet.widths, columnIndex, image.columns)-2*imagePadding)
		fitted := fitWidth(image.width, image.height, boxWidth)
		height = max(height, float64(fitted.height+2*imagePadding)*pointsPerPixel)
	}
	return height
}

func (w *workbook) anchorRowImages(sheet *openSheet, cells []gridCell, rowIndex int, rowHeightPoints float64) error {
	drawing, err := w.drawingOf(sheet)
	if err != nil {
		return err
	}
	boxHeight := max(1, rowPixels(rowHeightPoints)-2*imagePadding)
	for columnIndex := range cells {
		cell := &cells[columnIndex]
		image := cell.image
		if image == nil {
			continue
		}
		boxWidth := max(1, spanPixels(sheet.widths, columnIndex, image.columns)-2*imagePadding)
		widthFitted := fitWidth(image.width, image.height, boxWidth)
		size := fitBox(widthFitted.width, widthFitted.height, boxWidth, boxHeight)
		horizontal := alignMiddle
		switch cell.style.TextAlign {
		case "left":
			horizontal = alignStart
		case "right":
			horizontal = alignEnd
		}
		verticalName := cell.style.VerticalAlign
		if verticalName == "" && columnIndex < len(sheet.columnOverrides) {
			verticalName = sheet.columnOverrides[columnIndex].VerticalAlign
		}
		vertical := alignMiddle
		switch verticalName {
		case "top":
			vertical = alignStart
		case "bottom":
			vertical = alignEnd
		}
		x := imagePadding + alignedOffset(boxWidth-size.width, horizontal)
		y := imagePadding + alignedOffset(boxHeight-size.height, vertical)
		drawing.pending = appendCellAnchor(drawing.pending, drawing.nextShapeID(), drawing.relationshipID(image.media), image.alt, sheet.widths, columnIndex, rowIndex, x, y, size)
		if err := drawing.flushWhenFull(); err != nil {
			return err
		}
	}
	return nil
}
