package xlsx

type textScanner struct {
	text     string
	position int
}

func (s *textScanner) done() bool {
	return s.position == len(s.text)
}

func (s *textScanner) peek() byte {
	if s.done() {
		return 0
	}
	return s.text[s.position]
}

func (s *textScanner) accept(characters string) bool {
	if s.done() {
		return false
	}
	for index := 0; index < len(characters); index++ {
		if s.text[s.position] == characters[index] {
			s.position++
			return true
		}
	}
	return false
}

func isDigit(character byte) bool {
	return character >= '0' && character <= '9'
}

func (s *textScanner) fixedNumber(count int) (int, bool) {
	if s.position+count > len(s.text) {
		return 0, false
	}
	value := 0
	for index := 0; index < count; index++ {
		character := s.text[s.position+index]
		if !isDigit(character) {
			return 0, false
		}
		value = value*10 + int(character-'0')
	}
	s.position += count
	return value, true
}

func (s *textScanner) fraction() int {
	milliseconds := 0
	digits := 0
	for !s.done() && isDigit(s.peek()) {
		if digits < 3 {
			milliseconds = milliseconds*10 + int(s.peek()-'0')
			digits++
		}
		s.position++
	}
	for ; digits < 3; digits++ {
		milliseconds *= 10
	}
	return milliseconds
}

func (s *textScanner) date(parts *dateParts) bool {
	var valid [5]bool
	parts.year, valid[0] = s.fixedNumber(4)
	valid[1] = s.accept("-")
	parts.month, valid[2] = s.fixedNumber(2)
	valid[3] = s.accept("-")
	parts.day, valid[4] = s.fixedNumber(2)
	return valid == [5]bool{true, true, true, true, true}
}

func (s *textScanner) clock(parts *dateParts) (hasTime bool, valid bool) {
	if !s.accept("Tt ") {
		return false, true
	}
	var hoursValid, minutesValid bool
	parts.hours, hoursValid = s.fixedNumber(2)
	separatorValid := s.accept(":")
	parts.minutes, minutesValid = s.fixedNumber(2)
	if !hoursValid || !separatorValid || !minutesValid {
		return true, false
	}
	if !s.accept(":") {
		return true, true
	}
	var secondsValid bool
	parts.seconds, secondsValid = s.fixedNumber(2)
	if !secondsValid {
		return true, false
	}
	if s.accept(".") {
		if !isDigit(s.peek()) {
			return true, false
		}
		parts.milliseconds = s.fraction()
	}
	return true, true
}

func (s *textScanner) zone() (offsetSeconds int, hasOffset bool, valid bool) {
	if s.done() {
		return 0, false, true
	}
	if s.accept("Zz") {
		return 0, true, true
	}
	sign := s.peek()
	if !s.accept("+-") {
		return 0, false, false
	}
	hours, hoursValid := s.fixedNumber(2)
	s.accept(":")
	minutes, minutesValid := s.fixedNumber(2)
	offsetSeconds = hours*3600 + minutes*60
	if sign == '-' {
		offsetSeconds = -offsetSeconds
	}
	valid = hoursValid && minutesValid && hours <= 23 && minutes <= 59
	return offsetSeconds, true, valid
}

func scanISODate(text string) (parts dateParts, offsetSeconds int, hasOffset bool, valid bool) {
	scanner := textScanner{text: text}
	if !scanner.date(&parts) {
		return parts, 0, false, false
	}
	hasTime, clockValid := scanner.clock(&parts)
	if !clockValid {
		return parts, 0, false, false
	}
	if !hasTime {
		return parts, 0, false, scanner.done()
	}
	offsetSeconds, hasOffset, valid = scanner.zone()
	return parts, offsetSeconds, hasOffset, valid && scanner.done()
}

func isPlainNumber(text string) bool {
	scanner := textScanner{text: text}
	scanner.accept("-")
	if scanner.accept("0") {
		return scanner.decimalTail()
	}
	if !isDigit(scanner.peek()) {
		return false
	}
	for isDigit(scanner.peek()) {
		scanner.position++
	}
	return scanner.decimalTail()
}

func (s *textScanner) decimalTail() bool {
	if s.done() {
		return true
	}
	if !s.accept(".") || !isDigit(s.peek()) {
		return false
	}
	for isDigit(s.peek()) {
		s.position++
	}
	return s.done()
}
