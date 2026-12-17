package xlsx

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

const (
	framesMessage  = "The file is the main page of an Excel web page with frames. The data is in the files of the folder next to it, for example sheet001.htm. Open the file in Excel and save it as .xlsx."
	noTableMessage = "The file is an HTML page with no table. The reader reads the <table> elements of an HTML file."
)

type textBook interface {
	sheetList() []SheetInfo
	rows(options ReadOptions, sheet int, yield func(ReadRow, error) bool) error
}

func typingOf(options ReadOptions) textTyping {
	location := options.Location
	if location == nil {
		location = time.Local
	}
	return textTyping{types: !options.NoTypes, dates: !options.SerialDates, location: location}
}

type htmlIndexHandler struct {
	formats      *htmlClassFormats
	framesetSeen bool
	starts       []int64
	ends         []int64
	stack        []int
	tracker      htmlTableTracker
}

func newHTMLIndexHandler() *htmlIndexHandler {
	handler := &htmlIndexHandler{formats: newHTMLClassFormats()}
	handler.tracker.listener = handler
	return handler
}

func (h *htmlIndexHandler) wantsText() bool {
	return false
}

func (h *htmlIndexHandler) startTag(name []byte, attributes *htmlAttributes, offset int64) error {
	switch string(name) {
	case "frameset":
		h.framesetSeen = true
	case "meta":
		if attributes != nil {
			if value, found := attributes.get("name"); found && strings.ToLower(jsTrim(string(value))) == "excel workbook frameset" {
				h.framesetSeen = true
			}
		}
	}
	return h.tracker.startTag(name, attributes, offset)
}

func (h *htmlIndexHandler) endTag(name []byte, _ int64, endOffset int64) error {
	return h.tracker.endTag(name, endOffset)
}

func (h *htmlIndexHandler) text(_ []byte) error {
	return nil
}

func (h *htmlIndexHandler) styleText(text []byte) error {
	h.formats.addStyleText(string(text))
	return nil
}

func (h *htmlIndexHandler) tableOpen(_ int, offset int64) error {
	if len(h.starts) >= maxSheets {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d sheets", maxSheets))
	}
	h.stack = append(h.stack, len(h.starts))
	h.starts = append(h.starts, offset)
	h.ends = append(h.ends, 0)
	return nil
}

func (h *htmlIndexHandler) tableClose(_ int, endOffset int64) error {
	index := h.stack[len(h.stack)-1]
	h.stack = h.stack[:len(h.stack)-1]
	h.ends[index] = endOffset
	return nil
}

func (h *htmlIndexHandler) rowOpen(_ int) error {
	return nil
}

func (h *htmlIndexHandler) rowClose(_ int) error {
	return nil
}

func (h *htmlIndexHandler) cellOpen(_ int, _ []byte, _ *htmlAttributes) error {
	return nil
}

func (h *htmlIndexHandler) cellClose(_ int) error {
	return nil
}

type htmlBook struct {
	file    *textFile
	starts  []int64
	ends    []int64
	formats *htmlClassFormats
	budget  *readBudget
	text    *textBudget
	closed  *atomic.Bool
	sheets  []SheetInfo
}

func openHTMLBook(file *textFile, budget *readBudget, text *textBudget, closed *atomic.Bool) (*htmlBook, error) {
	index := newHTMLIndexHandler()
	tokenizer := newHTMLTokenizer(index, file.eightBit(), []string{"meta", "frameset"}, file.start)
	reader := newRangeReader(file.source, file.start, file.end, budget, closed)
	for {
		block, err := reader.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if err := tokenizer.write(block); err != nil {
			return nil, err
		}
	}
	if err := tokenizer.end(); err != nil {
		return nil, err
	}
	if err := index.tracker.finish(file.end); err != nil {
		return nil, err
	}
	if len(index.starts) == 0 {
		if index.framesetSeen {
			return nil, readError(CodeUnsupported, framesMessage)
		}
		return nil, readError(CodeUnsupported, noTableMessage)
	}
	book := &htmlBook{file: file, starts: index.starts, ends: index.ends, formats: index.formats, budget: budget, text: text, closed: closed}
	for position := range index.starts {
		book.sheets = append(book.sheets, SheetInfo{Name: fmt.Sprintf("Table%d", position+1), Index: position, State: SheetVisible, Type: SheetWorksheet})
	}
	return book, nil
}

func (b *htmlBook) sheetList() []SheetInfo {
	return b.sheets
}

func (b *htmlBook) rows(options ReadOptions, sheet int, yield func(ReadRow, error) bool) error {
	handler := newHTMLRowsHandler(htmlConversion{text: b.text, typing: typingOf(options), formats: b.formats}, yield)
	start, end := b.starts[sheet], b.ends[sheet]
	tokenizer := newHTMLTokenizer(handler, b.file.eightBit(), []string{"td", "th", "tr"}, start)
	reader := newRangeReader(b.file.source, start, end, b.budget, b.closed)
	for {
		block, err := reader.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if err := tokenizer.write(block); err != nil {
			return stoppedAsNil(err)
		}
	}
	if err := tokenizer.end(); err != nil {
		return stoppedAsNil(err)
	}
	return stoppedAsNil(handler.finish(end))
}

func stoppedAsNil(err error) error {
	if errors.Is(err, errReadStopped) {
		return nil
	}
	return err
}
