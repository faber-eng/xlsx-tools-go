package xlsx

import "fmt"

type odsCellText struct {
	buffer            []byte
	units             int
	paragraphs        int
	firstParagraphEnd int
	pendingSpace      bool
	started           bool
}

func (c *odsCellText) reset() {
	c.buffer = c.buffer[:0]
	c.units = 0
	c.paragraphs = 0
	c.firstParagraphEnd = 0
	c.pendingSpace = false
	c.started = false
}

func (c *odsCellText) beginParagraph() error {
	if c.paragraphs > 0 {
		if err := c.appendByte('\n'); err != nil {
			return err
		}
	}
	c.paragraphs++
	c.pendingSpace = false
	c.started = false
	return nil
}

func (c *odsCellText) endParagraph() {
	if c.paragraphs == 1 {
		c.firstParagraphEnd = len(c.buffer)
	}
	c.pendingSpace = false
}

func (c *odsCellText) text(text []byte) error {
	start := -1
	for index, code := range text {
		if !isXMLSpace(code) {
			if start < 0 {
				start = index
			}
			continue
		}
		if start >= 0 {
			if err := c.appendWords(text[start:index]); err != nil {
				return err
			}
			start = -1
		}
		if c.started {
			c.pendingSpace = true
		}
	}
	if start >= 0 {
		return c.appendWords(text[start:])
	}
	return nil
}

func (c *odsCellText) spaces(count int) error {
	if err := c.endRun(); err != nil {
		return err
	}
	if err := c.checkLength(count); err != nil {
		return err
	}
	c.units += count
	for range count {
		c.buffer = append(c.buffer, ' ')
	}
	return nil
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
	pending := c.pendingSpace
	c.pendingSpace = false
	c.started = true
	if pending {
		return c.appendByte(' ')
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
