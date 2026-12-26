package xlsx

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type imagePlacement struct {
	width   int
	height  int
	offsetX int
	offsetY int
	alt     string
}

type ImageOption func(*imagePlacement)

func WithImageSize(width, height int) ImageOption {
	return func(placement *imagePlacement) {
		placement.width = width
		placement.height = height
	}
}

func WithImageOffset(x, y int) ImageOption {
	return func(placement *imagePlacement) {
		placement.offsetX = x
		placement.offsetY = y
	}
}

func WithImageAlt(alt string) ImageOption {
	return func(placement *imagePlacement) {
		placement.alt = alt
	}
}

func rowHasImage(row Row) bool {
	for index := range row.Cells {
		if row.Cells[index].Image.spec != nil {
			return true
		}
	}
	return false
}

func imageSide(value int, name string) (int, error) {
	if value == 0 {
		return 0, nil
	}
	if value < 1 || value > maxImageSide {
		return 0, fmt.Errorf("xlsx: the image %s must be a number from 1 to %d", name, maxImageSide)
	}
	return value, nil
}

func (s *imageStore) resolveMedia(source ImageSource, where string) (int, bool, error) {
	if err := s.assertActive(); err != nil {
		return 0, false, err
	}
	if err := s.countAttempt(); err != nil {
		return 0, false, err
	}
	media, err := s.lookupOrResolve(source, where)
	if err != nil {
		var imageErr *ImageError
		if !errors.As(err, &imageErr) || !imageErr.IsSingleImage() || s.options.strict {
			return 0, false, err
		}
		s.skipped++
		return 0, false, nil
	}
	s.placements++
	return media, true, nil
}

func (s *imageStore) lookupOrResolve(source ImageSource, where string) (int, error) {
	if html, isHTML := source.(*htmlSource); isHTML {
		return s.resolveHTMLImage(html.src, where)
	}
	if media, found := s.cached(source); found {
		return media, nil
	}
	return s.resolve(source, where)
}

func hasDataURIPrefix(src string) bool {
	trimmed := jsTrimStart(src)
	return len(trimmed) >= 5 && strings.EqualFold(trimmed[:5], "data:")
}

func (s *imageStore) resolveHTMLImage(src, where string) (int, error) {
	if hasDataURIPrefix(src) {
		source := &dataURISource{uri: jsTrim(src)}
		if media, found := s.cached(source); found {
			return media, nil
		}
		return s.resolve(source, where)
	}
	if known, found := s.htmlSources[src]; found {
		if known == skippedMedia {
			return 0, newImageError(CodeImageSource, where+": the image src was skipped before", nil)
		}
		return known, nil
	}
	media, err := s.resolveHTMLSource(src, where)
	if err != nil {
		var imageErr *ImageError
		if errors.As(err, &imageErr) && imageErr.IsSingleImage() {
			s.rememberHTMLSource(src, skippedMedia)
		}
		return 0, err
	}
	s.rememberHTMLSource(src, media)
	return media, nil
}

func (s *imageStore) resolveHTMLSource(src, where string) (int, error) {
	source, err := s.resolverSource(src, where)
	if err != nil {
		return 0, err
	}
	if media, found := s.cached(source); found {
		return media, nil
	}
	return s.resolve(source, where)
}

func (s *imageStore) resolverSource(src, where string) (ImageSource, error) {
	resolver := s.options.resolveImage
	if resolver == nil {
		return nil, newImageError(CodeImageSource, where+": the HTML image src is not a data: URI, and the ResolveImage option is not set", nil)
	}
	source, err := resolver(src)
	if err != nil {
		return nil, newImageError(CodeImageSource, where+": ResolveImage failed: "+err.Error(), err)
	}
	if source == nil {
		return nil, newImageError(CodeImageSource, where+": ResolveImage gave no image for the src", nil)
	}
	return source, nil
}

func isEmptyValue(value Value) bool {
	if value.kind == ValueComment {
		return isEmptyValue(value.detail.comment.value)
	}
	return value.kind == ValueEmpty || ((value.kind == ValueText || value.kind == ValueRichText) && value.text == "")
}

func (w *Writer) resolveRowImages(row Row) (Row, error) {
	store, err := w.workbook.imageStore()
	if err != nil {
		return row, err
	}
	cells := slices.Clone(row.Cells)
	rowNumber := w.workbook.rowCount() + 1
	for index := range cells {
		spec := cells[index].Image.spec
		if spec == nil {
			continue
		}
		where := fmt.Sprintf("Image in row %d, cell %d", rowNumber, index+1)
		if err := resolveCellImage(store, &cells[index], spec, where); err != nil {
			return row, err
		}
	}
	row.Cells = cells
	return row, nil
}

func resolveCellImage(store *imageStore, cell *Cell, spec *imageSpec, where string) error {
	width, err := imageSide(spec.width, "width")
	if err != nil {
		return err
	}
	height, err := imageSide(spec.height, "height")
	if err != nil {
		return err
	}
	media, placed, err := store.resolveMedia(spec.source, where)
	if err != nil {
		return err
	}
	cell.Image = ImageValue{}
	if !placed {
		if isEmptyValue(cell.Value) && spec.alt != "" {
			if cell.Value.kind == ValueComment {
				cell.Value = cell.Value.withCommented(Text(spec.alt))
			} else {
				cell.Value = Text(spec.alt)
			}
		}
		return nil
	}
	entry := store.media[media]
	size := requestedSize(int(entry.width), int(entry.height), width, height)
	cell.placed = &placedImage{media: media, width: size.width, height: size.height, alt: spec.alt, columns: 1}
	return nil
}

type cellPosition struct {
	column int
	row    int
}

func scanCellReference(reference string) (position cellPosition, valid, inside bool) {
	letters := 0
	for letters < len(reference) && letters < 4 && isASCIILetter(reference[letters]) {
		letters++
	}
	digits := reference[min(letters, len(reference)):]
	valid = letters >= 1 && letters <= 3 && len(digits) >= 1 && len(digits) <= 7 && digits[0] != '0'
	for index := 0; valid && index < len(digits); index++ {
		valid = digits[index] >= '0' && digits[index] <= '9'
	}
	if !valid {
		return cellPosition{}, false, false
	}
	column := 0
	for index := 0; index < letters; index++ {
		column = column*26 + int(reference[index]&^0x20) - 64
	}
	row := 0
	for index := 0; index < len(digits); index++ {
		row = row*10 + int(digits[index]-'0')
	}
	if column > maxColumns || row > MaxRows {
		return cellPosition{}, true, false
	}
	return cellPosition{column: column - 1, row: row - 1}, true, true
}

func parseCellReference(reference string) (cellPosition, error) {
	position, valid, inside := scanCellReference(reference)
	if !valid {
		return cellPosition{}, fmt.Errorf("xlsx: the image cell %q is not a cell reference such as A1", reference)
	}
	if !inside {
		return cellPosition{}, fmt.Errorf("xlsx: the image cell %q is outside the sheet. The last cell is XFD%d", reference, MaxRows)
	}
	return position, nil
}

func isASCIILetter(character byte) bool {
	return (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
}

func pixelOffset(value int, name string) (int, error) {
	if value < 0 || value > maxImageSide {
		return 0, fmt.Errorf("xlsx: %s must be a whole number from 0 to %d", name, maxImageSide)
	}
	return value, nil
}

func (w *Writer) AddImage(source ImageSource, cell string, options ...ImageOption) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	if err := w.addImage(source, cell, options); err != nil {
		return w.fail(err)
	}
	return nil
}

func (w *Writer) addImage(source ImageSource, cell string, options []ImageOption) error {
	if w.closed {
		return errWriterClosed
	}
	var placement imagePlacement
	for _, apply := range options {
		apply(&placement)
	}
	position, err := parseCellReference(cell)
	if err != nil {
		return err
	}
	width, err := imageSide(placement.width, "width")
	if err != nil {
		return err
	}
	height, err := imageSide(placement.height, "height")
	if err != nil {
		return err
	}
	offsetX, err := pixelOffset(placement.offsetX, "offsetX")
	if err != nil {
		return err
	}
	offsetY, err := pixelOffset(placement.offsetY, "offsetY")
	if err != nil {
		return err
	}
	store, err := w.workbook.imageStore()
	if err != nil {
		return err
	}
	media, placed, err := store.resolveMedia(source, "Image at "+cell)
	if err != nil || !placed {
		return err
	}
	entry := store.media[media]
	size := requestedSize(int(entry.width), int(entry.height), width, height)
	return w.workbook.placeImage(media, size, placement.alt, position.column, position.row, offsetX, offsetY)
}

func htmlImageSide(text string) int {
	digits := jsTrim(text)
	if len(digits) >= 2 && strings.EqualFold(digits[len(digits)-2:], "px") {
		digits = digits[:len(digits)-2]
	}
	if len(digits) < 1 || len(digits) > 5 {
		return 0
	}
	side := 0
	for index := 0; index < len(digits); index++ {
		if digits[index] < '0' || digits[index] > '9' {
			return 0
		}
		side = side*10 + int(digits[index]-'0')
	}
	if side < 1 || side > maxImageSide {
		return 0
	}
	return side
}
