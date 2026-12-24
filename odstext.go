package xlsx

import "fmt"

type odsCellText struct {
	buffer            []byte
	units             int
	paragraphs        int
	firstParagraphEnd int
	pendingSpaces     int
	pendingBreak      bool
	started           bool
}

func (c *odsCellText) reset() {
	c.buffer = c.buffer[:0]
	c.units = 0
	c.paragraphs = 0
	c.firstParagraphEnd = 0
	c.dropRun()
	c.started = false
}

func (c *odsCellText) beginParagraph() error {
	if c.paragraphs > 0 {
		if err := c.appendByte('\n'); err != nil {
			return err
		}
	}
	c.paragraphs++
	c.started = false
	return nil
}

func (c *odsCellText) endParagraph() error {
	if c.pendingBreak {
		c.dropRun()
	} else if err := c.endRun(); err != nil {
		return err
	}
	if c.paragraphs == 1 {
		c.firstParagraphEnd = len(c.buffer)
	}
	return nil
}

func (c *odsCellText) text(text []byte) error {
	start := 0
	for index := 0; index < len(text); {
		if !isXMLSpace(text[index]) {
			index++
			continue
		}
		first, hasBreak := index, false
		for ; index < len(text) && isXMLSpace(text[index]); index++ {
			hasBreak = hasBreak || text[index] != ' '
		}
		if !hasBreak && first > start && index < len(text) {
			continue
		}
		if first > start {
			if err := c.appendWords(text[start:first]); err != nil {
				return err
			}
		}
		c.pendingSpaces = min(c.pendingSpaces+index-first, maxXMLTokenBytes+1)
		c.pendingBreak = c.pendingBreak || hasBreak
		start = index
	}
	if start < len(text) {
		return c.appendWords(text[start:])
	}
	return nil
}

func (c *odsCellText) spaces(count int) error {
	if err := c.endRun(); err != nil {
		return err
	}
	return c.appendSpaces(count)
}

func (c *odsCellText) tab() error {
	if err := c.endRun(); err != nil {
		return err
	}
	return c.appendByte('\t')
}

func (c *odsCellText) lineBreak() error {
	if err := c.endRun(); err != nil {
		return err
	}
	return c.appendByte('\n')
}

func (c *odsCellText) value() string {
	return string(c.buffer)
}

func (c *odsCellText) firstParagraph() string {
	return string(c.buffer[:c.firstParagraphEnd])
}

func (c *odsCellText) appendWords(words []byte) error {
	if err := c.endRun(); err != nil {
		return err
	}
	units := utf16UnitsOfBytes(words)
	if err := c.checkLength(units); err != nil {
		return err
	}
	c.units += units
	c.buffer = append(c.buffer, words...)
	return nil
}

func (c *odsCellText) endRun() error {
	count := c.pendingSpaces
	if c.pendingBreak {
		count = 0
		if c.started {
			count = 1
		}
	}
	c.dropRun()
	c.started = true
	return c.appendSpaces(count)
}

func (c *odsCellText) dropRun() {
	c.pendingSpaces = 0
	c.pendingBreak = false
}

func (c *odsCellText) appendSpaces(count int) error {
	if err := c.checkLength(count); err != nil {
		return err
	}
	c.units += count
	for range count {
		c.buffer = append(c.buffer, ' ')
	}
	return nil
}

func (c *odsCellText) checkLength(added int) error {
	if added > maxXMLTokenBytes-c.units {
		return readError(CodeLimit, fmt.Sprintf("A cell text is longer than %d characters", maxXMLTokenBytes))
	}
	return nil
}

func (c *odsCellText) appendByte(code byte) error {
	if err := c.checkLength(1); err != nil {
		return err
	}
	c.units++
	c.buffer = append(c.buffer, code)
	return nil
}
