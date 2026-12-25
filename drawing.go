package xlsx

import (
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

const (
	emuPerPixel          = 9525
	imagePadding         = 2
	pointsPerPixel       = 0.75
	defaultColumnPixels  = 64
	twipsPerPixel        = 15
	drawingBufferLength  = 64 * 1024
	lastAnchorColumn     = 16383
	lastAnchorRow        = 1048575
	drawingContentType   = "application/vnd.openxmlformats-officedocument.drawing+xml"
	chartContentType     = "application/vnd.openxmlformats-officedocument.drawingml.chart+xml"
	chartNamespace       = "http://schemas.openxmlformats.org/drawingml/2006/chart"
	drawingElement       = `<drawing r:id="rId1"/>`
	drawingHeader        = xmlDeclaration + `<xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="` + relationshipNamespace + `">`
	drawingFooter        = "</xdr:wsDr>"
	relationshipsOpening = xmlDeclaration + `<Relationships xmlns="` + packageRelationshipNS + `">`
)

type pixelSize struct {
	width  int
	height int
}

func columnPixels(width float64) int {
	if width == 0 {
		return defaultColumnPixels
	}
	return int((int64(math.Round(width*256)) + 18) * 7 / 256)
}

func widthAt(widths []float64, column int) float64 {
	if column < len(widths) {
		return widths[column]
	}
	return 0
}

func spanPixels(widths []float64, firstColumn, count int) int {
	total := 0
	for offset := 0; offset < count; offset++ {
		total += columnPixels(widthAt(widths, firstColumn+offset))
	}
	return total
}

func rowPixels(heightPoints float64) int {
	return int(math.Floor(math.Round(heightPoints*20) / twipsPerPixel))
}

func scaledSide(natural, other, otherNatural int) int {
	return int(min(max(1, int64(natural)*int64(other)/int64(otherNatural)), maxImageSide))
}

func clampSide(side int) int {
	return min(side, maxImageSide)
}

func requestedSize(naturalWidth, naturalHeight, width, height int) pixelSize {
	switch {
	case width != 0 && height != 0:
	case width != 0:
		height = scaledSide(naturalHeight, width, naturalWidth)
	case height != 0:
		width = scaledSide(naturalWidth, height, naturalHeight)
	default:
		width, height = naturalWidth, naturalHeight
	}
	return pixelSize{clampSide(width), clampSide(height)}
}

func fitWidth(width, height, boxWidth int) pixelSize {
	if width <= boxWidth {
		return pixelSize{width, height}
	}
	return pixelSize{boxWidth, scaledSide(height, boxWidth, width)}
}

func fitBox(width, height, boxWidth, boxHeight int) pixelSize {
	if width <= boxWidth && height <= boxHeight {
		return pixelSize{width, height}
	}
	if int64(width)*int64(boxHeight) > int64(height)*int64(boxWidth) {
		return pixelSize{boxWidth, scaledSide(height, boxWidth, width)}
	}
	return pixelSize{scaledSide(width, boxHeight, height), boxHeight}
}

type anchorAlign uint8

const (
	alignStart anchorAlign = iota
	alignMiddle
	alignEnd
)

func alignedOffset(space int, align anchorAlign) int {
	switch align {
	case alignStart:
		return 0
	case alignEnd:
		return space
	}
	return space / 2
}

func locateColumn(widths []float64, firstColumn, offset int) (column, columnOffset int) {
	column = firstColumn
	remaining := offset
	pixels := columnPixels(widthAt(widths, column))
	for remaining >= pixels && column < lastAnchorColumn {
		remaining -= pixels
		column++
		pixels = columnPixels(widthAt(widths, column))
	}
	if remaining >= pixels {
		remaining = max(0, pixels-1)
	}
	return column, remaining
}

func appendAnchorPoint(dst []byte, tag string, column, columnOffset, row, rowOffset int) []byte {
	dst = append(dst, "<xdr:"...)
	dst = append(dst, tag...)
	dst = append(dst, "><xdr:col>"...)
	dst = strconv.AppendInt(dst, int64(column), 10)
	dst = append(dst, "</xdr:col><xdr:colOff>"...)
	dst = strconv.AppendInt(dst, int64(columnOffset)*emuPerPixel, 10)
	dst = append(dst, "</xdr:colOff><xdr:row>"...)
	dst = strconv.AppendInt(dst, int64(row), 10)
	dst = append(dst, "</xdr:row><xdr:rowOff>"...)
	dst = strconv.AppendInt(dst, int64(rowOffset)*emuPerPixel, 10)
	dst = append(dst, "</xdr:rowOff></xdr:"...)
	dst = append(dst, tag...)
	return append(dst, '>')
}

func appendPictureXML(dst []byte, id, relationshipID int, alt string, size pixelSize) []byte {
	dst = append(dst, `<xdr:pic><xdr:nvPicPr><xdr:cNvPr id="`...)
	dst = strconv.AppendInt(dst, int64(id), 10)
	dst = append(dst, `" name="Picture `...)
	dst = strconv.AppendInt(dst, int64(id-1), 10)
	dst = append(dst, '"')
	if alt != "" {
		dst = append(dst, ` descr="`...)
		dst = appendEscapedXML(dst, capAltText(alt))
		dst = append(dst, '"')
	}
	dst = append(dst, `/><xdr:cNvPicPr><a:picLocks noChangeAspect="1"/></xdr:cNvPicPr></xdr:nvPicPr><xdr:blipFill><a:blip r:embed="rId`...)
	dst = strconv.AppendInt(dst, int64(relationshipID), 10)
	dst = append(dst, `"/><a:stretch><a:fillRect/></a:stretch></xdr:blipFill><xdr:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="`...)
	dst = strconv.AppendInt(dst, int64(size.width)*emuPerPixel, 10)
	dst = append(dst, `" cy="`...)
	dst = strconv.AppendInt(dst, int64(size.height)*emuPerPixel, 10)
	return append(dst, `"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></xdr:spPr></xdr:pic>`...)
}

func appendCellAnchor(dst []byte, id, relationshipID int, alt string, widths []float64, column, row, x, y int, size pixelSize) []byte {
	fromColumn, fromOffset := locateColumn(widths, column, x)
	toColumn, toOffset := locateColumn(widths, column, x+size.width)
	dst = append(dst, `<xdr:twoCellAnchor editAs="twoCell">`...)
	dst = appendAnchorPoint(dst, "from", fromColumn, fromOffset, row, y)
	dst = appendAnchorPoint(dst, "to", toColumn, toOffset, row, y+size.height)
	dst = appendPictureXML(dst, id, relationshipID, alt, size)
	return append(dst, `<xdr:clientData/></xdr:twoCellAnchor>`...)
}

func appendOneCellAnchorStart(dst []byte, column, row, offsetX, offsetY int, size pixelSize) []byte {
	dst = append(dst, `<xdr:oneCellAnchor>`...)
	dst = appendAnchorPoint(dst, "from", min(column, lastAnchorColumn), offsetX, min(row, lastAnchorRow), offsetY)
	dst = append(dst, `<xdr:ext cx="`...)
	dst = strconv.AppendInt(dst, int64(size.width)*emuPerPixel, 10)
	dst = append(dst, `" cy="`...)
	dst = strconv.AppendInt(dst, int64(size.height)*emuPerPixel, 10)
	return append(dst, `"/>`...)
}

func appendFixedAnchor(dst []byte, id, relationshipID int, alt string, column, row, offsetX, offsetY int, size pixelSize) []byte {
	dst = appendOneCellAnchorStart(dst, column, row, offsetX, offsetY, size)
	dst = appendPictureXML(dst, id, relationshipID, alt, size)
	return append(dst, `<xdr:clientData/></xdr:oneCellAnchor>`...)
}

func appendChartAnchor(dst []byte, id, relationshipID int, column, row, offsetX, offsetY int, size pixelSize) []byte {
	dst = appendOneCellAnchorStart(dst, column, row, offsetX, offsetY, size)
	dst = append(dst, `<xdr:graphicFrame macro=""><xdr:nvGraphicFramePr><xdr:cNvPr id="`...)
	dst = strconv.AppendInt(dst, int64(id), 10)
	dst = append(dst, `" name="Chart `...)
	dst = strconv.AppendInt(dst, int64(id-1), 10)
	dst = append(dst, `"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr><xdr:xfrm><a:off x="0" y="0"/><a:ext cx="`...)
	dst = strconv.AppendInt(dst, int64(size.width)*emuPerPixel, 10)
	dst = append(dst, `" cy="`...)
	dst = strconv.AppendInt(dst, int64(size.height)*emuPerPixel, 10)
	dst = append(dst, `"/></xdr:xfrm><a:graphic><a:graphicData uri="`+chartNamespace+`"><c:chart xmlns:c="`+chartNamespace+`" r:id="rId`...)
	dst = strconv.AppendInt(dst, int64(relationshipID), 10)
	return append(dst, `"/></a:graphicData></a:graphic></xdr:graphicFrame><xdr:clientData/></xdr:oneCellAnchor>`...)
}

type relationshipKind uint8

const (
	imageRelationship relationshipKind = iota
	chartRelationship
)

type drawingRelationship struct {
	kind   relationshipKind
	target int
}

type drawingSheet struct {
	workDirectory func() (string, error)
	assertActive  func() error
	name          string
	shapeCount    int
	relationships []drawingRelationship
	imageIDs      map[int]int
	pending       []byte
	file          *os.File
	path          string
	cipher        *spoolCipher
	cipherStart   spoolStart
	encryption    cipher.Stream
}

func newDrawingSheet(workDirectory func() (string, error), assertActive func() error, name string) *drawingSheet {
	return &drawingSheet{workDirectory: workDirectory, assertActive: assertActive, name: name, imageIDs: make(map[int]int)}
}

func (d *drawingSheet) nextShapeID() int {
	d.shapeCount++
	return d.shapeCount + 1
}

func (d *drawingSheet) relationshipID(media int) int {
	if id, found := d.imageIDs[media]; found {
		return id
	}
	d.relationships = append(d.relationships, drawingRelationship{kind: imageRelationship, target: media})
	id := len(d.relationships)
	d.imageIDs[media] = id
	return id
}

func (d *drawingSheet) chartRelationshipID(chart int) int {
	d.relationships = append(d.relationships, drawingRelationship{kind: chartRelationship, target: chart})
	return len(d.relationships)
}

func (d *drawingSheet) flushWhenFull() error {
	if len(d.pending) >= drawingBufferLength {
		return d.flush()
	}
	return nil
}

func (d *drawingSheet) flush() error {
	if len(d.pending) == 0 {
		return nil
	}
	if d.file == nil {
		directory, err := d.workDirectory()
		if err != nil {
			return err
		}
		path := filepath.Join(directory, d.name)
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("xlsx: cannot open the temporary file of the anchors: %w", err)
		}
		d.file = file
		d.path = path
		if err := d.startEncryption(); err != nil {
			return err
		}
	}
	if err := d.assertActive(); err != nil {
		return err
	}
	if d.encryption != nil {
		d.encryption.XORKeyStream(d.pending, d.pending)
	}
	if _, err := d.file.Write(d.pending); err != nil {
		return err
	}
	d.pending = d.pending[:0]
	return nil
}

func (d *drawingSheet) startEncryption() error {
	if d.cipher == nil {
		return nil
	}
	start, err := d.cipher.newStart()
	if err != nil {
		return err
	}
	d.cipherStart = start
	d.encryption = d.cipher.streamAt(start, 0)
	return nil
}

func (d *drawingSheet) writeTo(output io.Writer) error {
	if d.file == nil {
		if _, err := io.WriteString(output, drawingHeader); err != nil {
			return err
		}
		if _, err := output.Write(d.pending); err != nil {
			return err
		}
		_, err := io.WriteString(output, drawingFooter)
		return err
	}
	if err := d.flush(); err != nil {
		return err
	}
	if _, err := io.WriteString(output, drawingHeader); err != nil {
		return err
	}
	block := make([]byte, drawingBufferLength)
	var decryption cipher.Stream
	if d.cipher != nil {
		decryption = d.cipher.streamAt(d.cipherStart, 0)
	}
	var position int64
	for {
		read, err := d.file.ReadAt(block, position)
		if read > 0 {
			if decryption != nil {
				decryption.XORKeyStream(block[:read], block[:read])
			}
			if _, writeErr := output.Write(block[:read]); writeErr != nil {
				return writeErr
			}
			position += int64(read)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	_, err := io.WriteString(output, drawingFooter)
	return err
}

func (d *drawingSheet) close() error {
	var closeErr, removeErr error
	if d.file != nil {
		closeErr = d.file.Close()
		d.file = nil
	}
	if d.path != "" {
		removeErr = os.Remove(d.path)
		if errors.Is(removeErr, os.ErrNotExist) {
			removeErr = nil
		}
		d.path = ""
	}
	d.pending = nil
	return errors.Join(closeErr, removeErr)
}

func sheetRelationshipsXML(drawingNumber int) string {
	return relationshipsOpening +
		`<Relationship Id="rId1" Type="` + relationshipNamespace + `/drawing" Target="../drawings/drawing` + strconv.Itoa(drawingNumber) + `.xml"/>` +
		`</Relationships>`
}

func (d *drawingSheet) relationshipsXML(mediaName func(media int) string) string {
	items := make([]byte, 0, len(d.relationships)*128)
	for index, relationship := range d.relationships {
		items = append(items, `<Relationship Id="rId`...)
		items = strconv.AppendInt(items, int64(index+1), 10)
		if relationship.kind == imageRelationship {
			items = append(items, `" Type="`+relationshipNamespace+`/image" Target="../media/`...)
			items = append(items, mediaName(relationship.target)...)
		} else {
			items = append(items, `" Type="`+relationshipNamespace+`/chart" Target="../charts/chart`...)
			items = strconv.AppendInt(items, int64(relationship.target), 10)
			items = append(items, ".xml"...)
		}
		items = append(items, `"/>`...)
	}
	return relationshipsOpening + string(items) + `</Relationships>`
}
