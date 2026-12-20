package xlsx

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"unicode/utf8"
)

const (
	xmlOutputBufferBytes = 65536
	maxXMLTransformUnits = 1048576
	maxHeldWindowUnits   = 4194304
)

const (
	rewriteModeNone = iota
	rewriteModeDrop
	rewriteModeReplace
	rewriteModeTransform
)

var (
	errPauseWithInsertBefore = errors.New("A pause cannot go with insertBefore on the same tag. A pause takes only attribute edits and drop")
	errPauseWithInsertAfter  = errors.New("A pause cannot go with insertAfter on the same tag. A pause takes only attribute edits and drop")
	errPauseWithContentEdit  = errors.New("A pause cannot go with replaceContent or transformContent on the same tag. A pause takes only attribute edits and drop")
	errPauseWithHeldEdit     = errors.New("A pause cannot go with holdForChild, keepHeld, dropHeld or removeHeldAttribute on the same tag. A pause takes only attribute edits and drop")
)

var (
	errMaxUnitsNotPositive  = errors.New("transformContent needs maxUnits above 0")
	errOnlyInsertOnEndTag   = errors.New("Only insertBefore and insertAfter work on an end tag")
	errOneContentEdit       = errors.New("An element can have only one of replaceContent, transformContent and drop")
	errPauseAfterDeferred   = errors.New("pauseAfterTag cannot run after an attribute edit of a self-closing tag. Use pauseBefore, or put the pause on its end tag")
	errPauseBeforeAtEndEdit = errors.New("pauseBefore cannot run on the end tag of an element with replaced or transformed content")
)

type xmlRewriteHandler struct {
	wantsText bool
	open      func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error
	text      func(text []byte) error
	close     func(name []byte, edit *xmlTagEdit) error
}

type xmlTagEdit struct {
	names         []string
	values        []string
	present       []bool
	prefixedFirst []bool
	before        []byte
	after         []byte
	mode          int
	content       string
	transform     func(text string) (string, error)
	maxUnits      int
	isOpen        bool
	pause         func(output io.Writer) error
	pauseAfter    func(output io.Writer) error
	holdChild     bool
	keepHolding   bool
	dropHeldText  bool
	heldRemovals  []string
	err           error
	rewriter      *xmlRewriter
}

func (e *xmlTagEdit) reset(isOpen bool) {
	e.names = e.names[:0]
	e.values = e.values[:0]
	e.present = e.present[:0]
	e.prefixedFirst = e.prefixedFirst[:0]
	e.before = e.before[:0]
	e.after = e.after[:0]
	e.mode = rewriteModeNone
	e.content = ""
	e.transform = nil
	e.maxUnits = maxXMLTransformUnits
	e.isOpen = isOpen
	e.pause = nil
	e.pauseAfter = nil
	e.holdChild = false
	e.keepHolding = false
	e.dropHeldText = false
	e.heldRemovals = e.heldRemovals[:0]
	e.err = nil
}

func (e *xmlTagEdit) fail(err error) {
	if e.err == nil {
		e.err = err
	}
}

func (e *xmlTagEdit) rawTag() []byte {
	return e.rewriter.currentTag()
}

func (e *xmlTagEdit) tagAround(name string) (string, string) {
	tag := e.rawTag()
	if len(tag) == 0 {
		return "", ""
	}
	spans, closeAt := attributeSpans(tag, nil)
	index := findSpan(tag, spans, name, false)
	if index < 0 {
		return string(tag[:closeAt]) + " " + name + "=\"", "\"" + string(tag[closeAt:])
	}
	return string(tag[:spans[index].valueStart]), string(tag[spans[index].valueEnd:])
}

func (e *xmlTagEdit) pauseBefore(callback func(output io.Writer) error) {
	e.pause = callback
}

func (e *xmlTagEdit) pauseConflict() error {
	if e.pause == nil && e.pauseAfter == nil {
		return nil
	}
	switch {
	case len(e.before) > 0:
		return errPauseWithInsertBefore
	case len(e.after) > 0:
		return errPauseWithInsertAfter
	case e.mode == rewriteModeReplace || e.mode == rewriteModeTransform:
		return errPauseWithContentEdit
	case e.holdChild || e.keepHolding || e.dropHeldText || len(e.heldRemovals) > 0:
		return errPauseWithHeldEdit
	}
	return nil
}

func (e *xmlTagEdit) pauseAfterTag(callback func(output io.Writer) error) {
	e.pauseAfter = callback
}

func (e *xmlTagEdit) holdForChild() {
	if !e.isOpen {
		e.fail(errOnlyInsertOnEndTag)
		return
	}
	e.holdChild = true
}

func (e *xmlTagEdit) keepHeld() {
	e.keepHolding = true
}

func (e *xmlTagEdit) dropHeld() {
	e.dropHeldText = true
}

func (e *xmlTagEdit) removeHeldAttribute(name string) {
	e.heldRemovals = append(e.heldRemovals, name)
}

func (e *xmlTagEdit) setAttribute(name, value string, prefixed bool) {
	if !e.isOpen {
		e.fail(errOnlyInsertOnEndTag)
		return
	}
	e.names = append(e.names, name)
	e.values = append(e.values, value)
	e.present = append(e.present, true)
	e.prefixedFirst = append(e.prefixedFirst, prefixed)
}

func (e *xmlTagEdit) setAttributeBytes(name string, value []byte, prefixed bool) {
	if !e.isOpen {
		e.fail(errOnlyInsertOnEndTag)
		return
	}
	text := string(value)
	e.names = append(e.names, name)
	e.values = append(e.values, text)
	e.present = append(e.present, true)
	e.prefixedFirst = append(e.prefixedFirst, prefixed)
}

func (e *xmlTagEdit) removeAttribute(name string, prefixed bool) {
	if !e.isOpen {
		e.fail(errOnlyInsertOnEndTag)
		return
	}
	e.names = append(e.names, name)
	e.values = append(e.values, "")
	e.present = append(e.present, false)
	e.prefixedFirst = append(e.prefixedFirst, prefixed)
}

func (e *xmlTagEdit) requireContentEdit() bool {
	if !e.isOpen {
		e.fail(errOnlyInsertOnEndTag)
		return false
	}
	if e.mode != rewriteModeNone {
		e.fail(errOneContentEdit)
		return false
	}
	return true
}

func (e *xmlTagEdit) replaceContent(text string) {
	if e.requireContentEdit() {
		e.mode = rewriteModeReplace
		e.content = text
	}
}

func (e *xmlTagEdit) transformContent(change func(text string) (string, error), maxUnits int) {
	if maxUnits <= 0 {
		e.fail(errMaxUnitsNotPositive)
		return
	}
	if e.requireContentEdit() {
		e.mode = rewriteModeTransform
		e.transform = change
		e.maxUnits = maxUnits
	}
}

func (e *xmlTagEdit) drop() {
	if e.requireContentEdit() {
		e.mode = rewriteModeDrop
	}
}

func (e *xmlTagEdit) insertBefore(xml string) {
	e.before = appendPrefixedElements(e.before, xml, e.insertPrefix())
}

func (e *xmlTagEdit) insertAfter(xml string) {
	e.after = appendPrefixedElements(e.after, xml, e.insertPrefix())
}

func (e *xmlTagEdit) insertPrefix() string {
	if e.rewriter == nil || !e.rewriter.strict {
		return ""
	}
	prefix, err := e.rewriter.mainPrefix()
	if err != nil {
		e.fail(err)
	}
	return prefix
}

func appendPrefixedElements(dst []byte, xml, prefix string) []byte {
	if prefix == "" {
		return append(dst, xml...)
	}
	last := 0
	for index := 0; index+1 < len(xml); index++ {
		if xml[index] != '<' {
			continue
		}
		next := index + 1
		if xml[next] == '/' {
			next++
		}
		if next >= len(xml) {
			break
		}
		code := xml[next]
		if code >= 'a' && code <= 'z' || code >= 'A' && code <= 'Z' || code == '_' {
			dst = append(dst, xml[last:next]...)
			dst = append(dst, prefix...)
			dst = append(dst, ':')
			last = next
		}
	}
	return append(dst, xml[last:]...)
}

type attributeSpan struct {
	nameStart  int
	nameEnd    int
	start      int
	valueStart int
	valueEnd   int
	end        int
}

func byteAt(tag []byte, index int) byte {
	if index < 0 || index >= len(tag) {
		return 0
	}
	return tag[index]
}

func attributeSpans(tag []byte, spans []attributeSpan) ([]attributeSpan, int) {
	spans = spans[:0]
	length := len(tag)
	index := 1
	for index < length && !isXMLSpace(tag[index]) && tag[index] != '/' && tag[index] != '>' {
		index++
	}
	for {
		start := index
		for index < length && isXMLSpace(tag[index]) {
			index++
		}
		code := byteAt(tag, index)
		if index >= length || code == '>' || code == '/' {
			return spans, index
		}
		nameStart := index
		for index < length && tag[index] != '=' && !isXMLSpace(tag[index]) {
			index++
		}
		nameEnd := index
		for index < length && isXMLSpace(tag[index]) {
			index++
		}
		index++
		for index < length && isXMLSpace(tag[index]) {
			index++
		}
		quote := byteAt(tag, index)
		if quote != '"' && quote != '\'' {
			return spans, length
		}
		closing := bytes.IndexByte(tag[index+1:], quote)
		if closing < 0 {
			return spans, length
		}
		closing += index + 1
		spans = append(spans, attributeSpan{nameStart: nameStart, nameEnd: nameEnd, start: start, valueStart: index + 1, valueEnd: closing, end: closing + 1})
		index = closing + 1
	}
}

func findSpan(tag []byte, spans []attributeSpan, name string, prefixedFirst bool) int {
	if !prefixedFirst {
		for index := range spans {
			if string(tag[spans[index].nameStart:spans[index].nameEnd]) == name {
				return index
			}
		}
	}
	for index := range spans {
		full := tag[spans[index].nameStart:spans[index].nameEnd]
		if string(full) == name || bytes.HasPrefix(full, []byte("xmlns")) {
			continue
		}
		colon := bytes.IndexByte(full, ':')
		local := full
		if colon >= 0 {
			local = full[colon+1:]
		}
		if string(local) == name {
			return index
		}
	}
	if prefixedFirst {
		for index := range spans {
			if string(tag[spans[index].nameStart:spans[index].nameEnd]) == name {
				return index
			}
		}
	}
	return -1
}

func qualifiedNameOf(tag []byte) []byte {
	end := 1
	for end < len(tag) && !isXMLSpace(tag[end]) && tag[end] != '/' && tag[end] != '>' {
		end++
	}
	return tag[1:end]
}

func appendAttributeValue(dst []byte, value string) []byte {
	start := len(dst)
	dst = appendEscapedXML(dst, value)
	escaped := dst[start:]
	if bytes.IndexAny(escaped, "\t\n\r'") < 0 {
		return dst
	}
	rebuilt := make([]byte, 0, len(escaped)+16)
	for _, character := range escaped {
		switch character {
		case '\t':
			rebuilt = append(rebuilt, "&#9;"...)
		case '\n':
			rebuilt = append(rebuilt, "&#10;"...)
		case '\r':
			rebuilt = append(rebuilt, "&#13;"...)
		case '\'':
			rebuilt = append(rebuilt, "&apos;"...)
		default:
			rebuilt = append(rebuilt, character)
		}
	}
	return append(dst[:start], rebuilt...)
}

type attributeEdits struct {
	names         []string
	values        []string
	present       []bool
	prefixedFirst []bool
}

type replacedSpan struct {
	span    attributeSpan
	text    string
	present bool
}

func (r *xmlRewriter) lastEditOf(tag []byte, edits attributeEdits, spans []attributeSpan, index int) bool {
	span := findSpan(tag, spans, edits.names[index], edits.prefixedFirst[index])
	for later := index + 1; later < len(edits.names); later++ {
		if span < 0 {
			if edits.names[later] == edits.names[index] {
				return false
			}
		} else if findSpan(tag, spans, edits.names[later], edits.prefixedFirst[later]) == span {
			return false
		}
	}
	return true
}

func (r *xmlRewriter) rewriteTag(tag []byte, edits attributeEdits) []byte {
	var closeAt int
	r.spans, closeAt = attributeSpans(tag, r.spans)
	spans := r.spans
	r.replaced = r.replaced[:0]
	r.added = r.added[:0]
	for index := range edits.names {
		if !r.lastEditOf(tag, edits, spans, index) {
			continue
		}
		found := findSpan(tag, spans, edits.names[index], edits.prefixedFirst[index])
		if found < 0 {
			if edits.present[index] {
				r.added = append(r.added, ' ')
				r.added = append(r.added, edits.names[index]...)
				r.added = append(r.added, '=', '"')
				r.added = appendAttributeValue(r.added, edits.values[index])
				r.added = append(r.added, '"')
			}
			continue
		}
		r.replaced = append(r.replaced, replacedSpan{span: spans[found], text: edits.values[index], present: edits.present[index]})
	}
	slices.SortStableFunc(r.replaced, func(left, right replacedSpan) int { return left.span.start - right.span.start })
	output := r.tagScratch[:0]
	last := 0
	for _, item := range r.replaced {
		span := item.span
		if span.start < last {
			continue
		}
		if !item.present {
			output = append(output, tag[last:span.start]...)
		} else {
			output = append(output, tag[last:span.valueStart]...)
			output = appendAttributeValue(output, item.text)
			output = append(output, tag[span.valueEnd:span.end]...)
		}
		last = span.end
	}
	output = append(output, tag[last:closeAt]...)
	output = append(output, r.added...)
	output = append(output, tag[closeAt:]...)
	r.tagScratch = output
	return output
}

type xmlRewriter struct {
	handler *xmlRewriteHandler
	scanner *xmlScanner
	part    string
	out     *bufio.Writer
	err     error
	edit    xmlTagEdit

	window      []byte
	windowStart int64
	cursor      int
	strict      bool

	dropDepth     int
	mode          int
	selfClosing   bool
	hasDeferred   bool
	deferredTag   []byte
	deferredAfter []byte
	hasHeld       bool
	heldScanned   int
	heldUnits     int
	inEvent       bool
	heldTag       []byte
	qualifiedName []byte
	captured      []byte
	capturedUnits int
	transform     func(text string) (string, error)
	content       string
	maxUnits      int
	wantsText     bool

	spans      []attributeSpan
	replaced   []replacedSpan
	added      []byte
	tagScratch []byte
	copyBuffer []byte
}

type xmlRewriterEvents struct {
	rewriter *xmlRewriter
}

func (e xmlRewriterEvents) wantsText() bool { return e.rewriter.wantsText }

func (e xmlRewriterEvents) open(name []byte, attributes *xmlAttributes) error {
	e.rewriter.inEvent = true
	defer func() { e.rewriter.inEvent = false }()
	return e.rewriter.onOpen(name, attributes)
}

func (e xmlRewriterEvents) text(text []byte) error { return e.rewriter.onText(text) }

func (e xmlRewriterEvents) close(name []byte) error {
	e.rewriter.inEvent = true
	defer func() { e.rewriter.inEvent = false }()
	return e.rewriter.onClose(name)
}

type xmlWindowReader struct {
	rewriter *xmlRewriter
	source   io.Reader
}

func (w *xmlWindowReader) Read(buffer []byte) (int, error) {
	if err := w.rewriter.settle(); err != nil {
		return 0, err
	}
	count, err := w.source.Read(buffer)
	w.rewriter.window = append(w.rewriter.window, buffer[:count]...)
	return count, err
}

func newXMLRewriter(handler *xmlRewriteHandler, partName string, output io.Writer) *xmlRewriter {
	return buildXMLRewriter(handler, partName, output, false)
}

func newStrictXMLRewriter(handler *xmlRewriteHandler, partName string, output io.Writer) *xmlRewriter {
	return buildXMLRewriter(handler, partName, output, true)
}

func buildXMLRewriter(handler *xmlRewriteHandler, partName string, output io.Writer, strict bool) *xmlRewriter {
	rewriter := &xmlRewriter{
		handler:   handler,
		part:      partName,
		out:       bufio.NewWriterSize(output, xmlOutputBufferBytes),
		maxUnits:  maxXMLTransformUnits,
		wantsText: handler.wantsText,
		strict:    strict,
	}
	rewriter.edit.rewriter = rewriter
	events := xmlRewriterEvents{rewriter: rewriter}
	if strict {
		rewriter.scanner = &xmlScanner{handler: events, part: partName, strict: true}
	} else {
		rewriter.scanner = newXMLScanner(events, partName)
	}
	return rewriter
}

func (r *xmlRewriter) mainPrefix() (string, error) {
	return r.scanner.mainPrefix(r.scanner.tagName())
}

func (r *xmlRewriter) tagName() string {
	return string(r.scanner.tagName())
}

func rewriteXML(source io.Reader, handler *xmlRewriteHandler, partName string, output io.Writer) error {
	return newXMLRewriter(handler, partName, output).run(source)
}

func rewriteXMLStrict(source io.Reader, handler *xmlRewriteHandler, partName string, output io.Writer) error {
	return newStrictXMLRewriter(handler, partName, output).run(source)
}

func (r *xmlRewriter) run(source io.Reader) error {
	if err := r.scanner.scan(&xmlWindowReader{rewriter: r, source: source}); err != nil {
		return err
	}
	r.emit(r.window[r.cursor:])
	r.window = r.window[:0]
	r.cursor = 0
	if r.err != nil {
		return r.err
	}
	return r.out.Flush()
}

func (r *xmlRewriter) Write(chunk []byte) (int, error) {
	r.emit(chunk)
	if r.err != nil {
		return 0, r.err
	}
	return len(chunk), nil
}

func (r *xmlRewriter) emit(chunk []byte) {
	if r.err == nil && len(chunk) > 0 {
		_, r.err = r.out.Write(chunk)
	}
}

func (r *xmlRewriter) emitString(text string) {
	if r.err == nil && len(text) > 0 {
		_, r.err = r.out.WriteString(text)
	}
}

func (r *xmlRewriter) currentTag() []byte {
	if !r.inEvent {
		return nil
	}
	from := r.scanner.start - r.windowStart
	to := r.scanner.finish - r.windowStart
	if from < 0 || to > int64(len(r.window)) || from > to {
		return nil
	}
	return r.window[from:to]
}

func (r *xmlRewriter) heldLimitError() error {
	return readError(CodeLimit, fmt.Sprintf("The XML has more than %d characters after a held tag", maxHeldWindowUnits))
}

func (r *xmlRewriter) countHeldTo(end int) {
	position := max(r.heldScanned, r.cursor)
	for position < end {
		tail := r.window[position:end]
		if !utf8.FullRune(tail) {
			break
		}
		code, size := utf8.DecodeRune(tail)
		if code >= 0x10000 {
			r.heldUnits += 2
		} else {
			r.heldUnits++
		}
		position += size
	}
	r.heldScanned = position
}

func (r *xmlRewriter) countHeldWindow() error {
	r.countHeldTo(len(r.window))
	if r.heldUnits > maxHeldWindowUnits {
		return r.heldLimitError()
	}
	return nil
}

func (r *xmlRewriter) checkHeldDistance(tokenStart int64) error {
	end := int(tokenStart - r.windowStart)
	if end > len(r.window) || end <= r.cursor {
		return nil
	}
	if end-r.cursor > 4*maxHeldWindowUnits {
		return r.heldLimitError()
	}
	if r.heldScanned >= end {
		return nil
	}
	r.countHeldTo(end)
	if r.heldUnits > maxHeldWindowUnits {
		return r.heldLimitError()
	}
	return nil
}

func (r *xmlRewriter) settle() error {
	if r.err != nil {
		return r.err
	}
	consumed := int(r.scanner.origin - r.windowStart)
	switch {
	case r.dropDepth > 0:
		if consumed > r.cursor {
			r.cursor = consumed
		}
	case !r.hasHeld:
		r.copyTo(r.scanner.origin)
	}
	if r.hasHeld {
		if err := r.countHeldWindow(); err != nil {
			return err
		}
	}
	if r.cursor > 0 {
		remaining := copy(r.window, r.window[r.cursor:])
		r.window = r.window[:remaining]
		r.windowStart += int64(r.cursor)
		r.heldScanned = max(r.heldScanned-r.cursor, 0)
		r.cursor = 0
	}
	return nil
}

func (r *xmlRewriter) copyTo(offset int64) {
	end := int(offset - r.windowStart)
	if end > r.cursor {
		r.emit(r.window[r.cursor:end])
		r.cursor = end
	}
}

func (r *xmlRewriter) skipTo(offset int64) {
	end := int(offset - r.windowStart)
	if end > r.cursor {
		r.cursor = end
	}
}

func (r *xmlRewriter) afterHandler() error {
	if r.err != nil {
		return r.err
	}
	if r.edit.err != nil {
		return r.edit.err
	}
	r.wantsText = r.handler.wantsText
	return nil
}

func (r *xmlRewriter) onText(text []byte) error {
	if r.dropDepth > 0 {
		if r.mode == rewriteModeTransform {
			r.captured = append(r.captured, text...)
			r.capturedUnits += utf16UnitsOfBytes(text)
			if r.capturedUnits > r.maxUnits {
				return readError(CodeLimit, fmt.Sprintf("An element has more than %d characters of text", r.maxUnits))
			}
		}
		return nil
	}
	if r.handler.text != nil {
		return r.handler.text(text)
	}
	return nil
}

func (r *xmlRewriter) onOpen(name []byte, attributes *xmlAttributes) error {
	r.edit.pauseAfter = nil
	if err := r.openCore(name, attributes); err != nil {
		return err
	}
	return r.afterTagPause()
}

func (r *xmlRewriter) afterTagPause() error {
	if r.edit.pauseAfter == nil {
		return nil
	}
	if r.hasDeferred {
		return errPauseAfterDeferred
	}
	r.copyTo(r.scanner.finish)
	return r.runPauseFunc(r.edit.pauseAfter)
}

func (r *xmlRewriter) openCore(name []byte, attributes *xmlAttributes) error {
	if r.dropDepth > 0 {
		r.dropDepth++
		return nil
	}
	if r.hasHeld {
		if err := r.checkHeldDistance(r.scanner.start); err != nil {
			return err
		}
	}
	edit := &r.edit
	edit.reset(true)
	if r.handler.open != nil {
		if err := r.handler.open(name, attributes, edit); err != nil {
			return err
		}
	}
	if err := r.afterHandler(); err != nil {
		return err
	}
	if err := edit.pauseConflict(); err != nil {
		return err
	}
	if edit.dropHeldText && r.hasHeld {
		r.skipTo(r.scanner.start)
		r.heldUnits = 0
		r.heldScanned = r.cursor
	}
	if err := r.flushHeld(); err != nil {
		return err
	}
	tokenStart := r.scanner.start
	tokenEnd := r.scanner.finish
	hasAttributeEdit := len(edit.names) > 0
	if edit.pause != nil {
		r.copyTo(tokenStart)
		if err := r.runPause(edit); err != nil {
			return err
		}
	}
	tagStart := int(tokenStart - r.windowStart)
	tagEnd := int(tokenEnd - r.windowStart)
	if edit.holdChild && edit.mode == rewriteModeNone && r.window[tagEnd-2] != '/' {
		r.copyTo(tokenStart)
		r.emit(edit.before)
		held := r.window[tagStart:tagEnd]
		if hasAttributeEdit {
			held = r.rewriteTag(held, attributeEdits{edit.names, edit.values, edit.present, edit.prefixedFirst})
		}
		r.heldTag = append(r.heldTag[:0], held...)
		r.hasHeld = true
		r.heldScanned = 0
		r.heldUnits = 0
		r.skipTo(tokenEnd)
		return r.err
	}
	if !hasAttributeEdit && len(edit.before) == 0 && len(edit.after) == 0 && edit.mode == rewriteModeNone {
		return nil
	}
	r.copyTo(tokenStart)
	r.emit(edit.before)
	tag := r.window[tagStart:tagEnd]
	selfClosing := tag[len(tag)-2] == '/'
	if hasAttributeEdit {
		tag = r.rewriteTag(tag, attributeEdits{edit.names, edit.values, edit.present, edit.prefixedFirst})
	}
	switch edit.mode {
	case rewriteModeDrop:
		r.skipTo(tokenEnd)
		r.dropDepth = 1
		r.mode = rewriteModeDrop
		r.emit(edit.after)
		return r.err
	case rewriteModeReplace, rewriteModeTransform:
		r.selfClosing = selfClosing
		r.qualifiedName = append(r.qualifiedName[:0], qualifiedNameOf(tag)...)
		if selfClosing {
			r.emit(tag[:len(tag)-2])
			r.emitString(">")
		} else {
			r.emit(tag)
		}
		r.emit(edit.after)
		r.skipTo(tokenEnd)
		r.dropDepth = 1
		r.mode = edit.mode
		r.captured = r.captured[:0]
		r.capturedUnits = 0
		r.transform = edit.transform
		r.content = edit.content
		r.maxUnits = edit.maxUnits
		r.wantsText = edit.mode == rewriteModeTransform || r.handler.wantsText
		return r.err
	}
	r.skipTo(tokenEnd)
	if selfClosing {
		r.deferredTag = append(r.deferredTag[:0], tag...)
		r.deferredAfter = append(r.deferredAfter[:0], edit.after...)
		r.hasDeferred = true
		return r.err
	}
	r.emit(tag)
	r.emit(edit.after)
	return r.err
}

func (r *xmlRewriter) runPause(edit *xmlTagEdit) error {
	return r.runPauseFunc(edit.pause)
}

func (r *xmlRewriter) runPauseFunc(pause func(output io.Writer) error) error {
	if r.err != nil {
		return r.err
	}
	if err := pause(r); err != nil {
		return err
	}
	return r.err
}

func (r *xmlRewriter) flushHeld() error {
	if !r.hasHeld {
		return nil
	}
	if r.edit.keepHolding {
		return r.checkHeldDistance(r.scanner.finish)
	}
	removals := r.edit.heldRemovals
	r.hasHeld = false
	r.heldScanned = 0
	r.heldUnits = 0
	tag := r.heldTag
	if len(removals) > 0 {
		tag = r.rewriteTag(tag, attributeEdits{
			names:         removals,
			values:        make([]string, len(removals)),
			present:       make([]bool, len(removals)),
			prefixedFirst: make([]bool, len(removals)),
		})
	}
	r.emit(tag)
	return nil
}

func (r *xmlRewriter) onClose(name []byte) error {
	r.edit.pauseAfter = nil
	if err := r.closeCore(name); err != nil {
		return err
	}
	return r.afterTagPause()
}

func (r *xmlRewriter) closeCore(name []byte) error {
	if r.dropDepth > 0 {
		r.dropDepth--
		if r.dropDepth == 0 {
			return r.endDrop(name)
		}
		return nil
	}
	if r.hasHeld {
		if err := r.checkHeldDistance(r.scanner.start); err != nil {
			return err
		}
	}
	edit := &r.edit
	edit.reset(false)
	if r.handler.close != nil {
		if err := r.handler.close(name, edit); err != nil {
			return err
		}
	}
	if err := r.afterHandler(); err != nil {
		return err
	}
	if err := edit.pauseConflict(); err != nil {
		return err
	}
	if err := r.flushHeld(); err != nil {
		return err
	}
	hasDeferred := r.hasDeferred
	r.hasDeferred = false
	tokenStart := r.scanner.start
	tokenEnd := r.scanner.finish
	if edit.pause != nil {
		if hasDeferred {
			r.emit(r.deferredTag)
			r.emit(r.deferredAfter)
		} else {
			r.copyTo(tokenStart)
		}
		return r.runPause(edit)
	}
	if len(edit.before) == 0 && len(edit.after) == 0 && !hasDeferred {
		return nil
	}
	switch {
	case hasDeferred:
		if len(edit.before) == 0 {
			r.emit(r.deferredTag)
			r.emit(r.deferredAfter)
		} else {
			deferred := r.deferredTag
			r.emit(deferred[:len(deferred)-2])
			r.emitString(">")
			r.emit(r.deferredAfter)
			r.emit(edit.before)
			r.emitString("</")
			r.emit(qualifiedNameOf(deferred))
			r.emitString(">")
		}
	case len(edit.before) > 0:
		r.copyTo(tokenStart)
		tagStart := int(tokenStart - r.windowStart)
		tagEnd := int(tokenEnd - r.windowStart)
		if r.window[tagStart+1] != '/' {
			tag := r.window[tagStart:tagEnd]
			r.emit(tag[:len(tag)-2])
			r.emitString(">")
			r.emit(edit.before)
			r.emitString("</")
			r.emit(qualifiedNameOf(tag))
			r.emitString(">")
			r.skipTo(tokenEnd)
		} else {
			r.emit(edit.before)
		}
	}
	if len(edit.after) > 0 {
		r.copyTo(tokenEnd)
		r.emit(edit.after)
	}
	return r.err
}

func (r *xmlRewriter) endDrop(name []byte) error {
	tokenStart := r.scanner.start
	tokenEnd := r.scanner.finish
	mode := r.mode
	r.mode = rewriteModeNone
	if mode == rewriteModeDrop {
		r.skipTo(tokenEnd)
		return r.err
	}
	content := r.content
	if mode == rewriteModeTransform {
		changed, err := r.transform(string(r.captured))
		if err != nil {
			return err
		}
		content = changed
	}
	r.captured = r.captured[:0]
	r.copyBuffer = appendEscapedXML(r.copyBuffer[:0], content)
	r.emit(r.copyBuffer)
	edit := &r.edit
	edit.reset(false)
	if r.handler.close != nil {
		if err := r.handler.close(name, edit); err != nil {
			return err
		}
	}
	if err := r.afterHandler(); err != nil {
		return err
	}
	if err := edit.pauseConflict(); err != nil {
		return err
	}
	if edit.pause != nil {
		return errPauseBeforeAtEndEdit
	}
	if r.selfClosing {
		r.emit(edit.before)
		r.emitString("</")
		r.emit(r.qualifiedName)
		r.emitString(">")
		r.emit(edit.after)
	} else {
		r.skipTo(tokenStart)
		r.emit(edit.before)
		if len(edit.after) > 0 {
			r.copyTo(tokenEnd)
			r.emit(edit.after)
		}
	}
	return r.err
}
