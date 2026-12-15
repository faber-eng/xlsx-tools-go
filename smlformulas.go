package xlsx

import "fmt"

type smlFormulaState struct {
	hasFormula bool
	formula    string
	hasArray   bool
	arrayRange string
	areas      arrayAreas
}

func (s *smlFormulaState) read(attributes *xmlAttributes) {
	formula, found := attributes.get("Formula")
	s.hasFormula = found
	s.formula = ""
	if found {
		s.formula = string(formula)
	}
	arrayRange, found := attributes.get("ArrayRange")
	s.hasArray = found
	s.arrayRange = ""
	if found {
		s.arrayRange = string(arrayRange)
	}
}

func (h *smlRowsHandler) cellName() string {
	return string(appendCellReference(nil, h.rowNumber-1, h.cellColumn))
}

func (h *smlRowsHandler) badFormulaCell(reason string) error {
	return readError(CodeBadValue, fmt.Sprintf("Cell %s is not valid: %s", h.cellName(), reason))
}

func (h *smlRowsHandler) closeFormulaCell() (bool, error) {
	text, found, err := h.formulaText()
	if err != nil || !found {
		return false, err
	}
	array, err := h.arrayRange()
	if err != nil {
		return false, err
	}
	result := Value{}
	if h.hasData {
		if result, err = h.cellValue(); err != nil {
			return false, err
		}
	}
	if result.kind == ValueText {
		if err := h.chargeText(result.text); err != nil {
			return false, err
		}
	}
	if err := h.chargeText(text); err != nil {
		return false, err
	}
	h.store(FormulaValue{Formula: text, Result: result, Array: array}.Value())
	return true, nil
}

func (h *smlRowsHandler) formulaText() (string, bool, error) {
	text := validUTF8String([]byte(h.formula.formula))
	h.formula.formula = ""
	if len(text) > 0 && text[0] == '=' {
		text = text[1:]
	}
	if len(text) == 0 {
		return "", false, nil
	}
	if len(text) > maxR1C1FormulaChars && utf16Length(text) > maxR1C1FormulaChars {
		return "", false, formulaTooLong("Cell "+h.cellName(), maxR1C1FormulaChars)
	}
	converted, ok := r1c1ToA1Limited(text, h.rowNumber, h.cellColumn+1, 3*maxR1C1FormulaChars)
	if !ok || (len(converted) > maxR1C1FormulaChars && utf16Length(converted) > maxR1C1FormulaChars) {
		return "", false, formulaTooLong("Cell "+h.cellName(), maxR1C1FormulaChars)
	}
	return converted, true, nil
}

func (h *smlRowsHandler) arrayRange() (string, error) {
	f := &h.formula
	if !f.hasArray {
		if problem := f.areas.formulaProblem(h.rowNumber-1, h.cellColumn); problem != "" {
			return "", h.badFormulaCell("its formula " + problem)
		}
		return "", nil
	}
	converted, ok := r1c1RangeToA1(f.arrayRange, h.rowNumber, h.cellColumn+1)
	if !ok {
		return "", h.badFormulaCell(fmt.Sprintf("it has an array formula with the bad range \"%s\"", shownRef(f.arrayRange)))
	}
	bounds, _ := parseArrayBounds(converted)
	problem := arrayRangeProblem(bounds, h.rowNumber-1, h.cellColumn)
	if problem == "" {
		problem = f.areas.claim(bounds)
	}
	if problem != "" {
		return "", h.badFormulaCell(fmt.Sprintf("it has an array formula with the range \"%s\" that %s", converted, problem))
	}
	return converted, nil
}
