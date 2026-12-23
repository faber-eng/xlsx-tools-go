package xlsx

import (
	"errors"
	"fmt"
	"math"
)

const (
	defaultMaxTextBytes   int64 = 1 << 30
	defaultMaxCells       int64 = 500_000_000
	defaultMaxOutputBytes int64 = 4 << 30
)

func defaultOr(override, standard int64) int64 {
	if override != 0 {
		return override
	}
	return standard
}

func fieldLimit(value, override, standard int64) (limit int64, byDefault bool) {
	if value != 0 {
		return value, false
	}
	return defaultOr(override, standard), true
}

func limitReason(explicitName, defaultName string, byDefault bool) string {
	if byDefault {
		return fmt.Sprintf("This is the default of %s. Set a higher value, or math.MaxInt64 for no limit.", defaultName)
	}
	return fmt.Sprintf("This is the %s limit.", explicitName)
}

type cellAllowance struct {
	limit     int64
	remaining int64
	rows      int64
	uniform   bool
	byDefault bool
	option    string
	subject   string
}

func newCellAllowance(subject, option string, value, override int64) cellAllowance {
	limit, byDefault := fieldLimit(value, override, defaultMaxCells)
	return cellAllowance{limit: limit, remaining: limit, byDefault: byDefault, option: option, subject: subject}
}

func newHTMLAllowance(value, override int64) (cellAllowance, error) {
	if value < 0 {
		return cellAllowance{}, errors.New("xlsx: MaxHTMLCells must be a number of cells, 0 or more")
	}
	return newCellAllowance("The HTML made", "MaxHTMLCells", value, override), nil
}

func newConversionAllowance(value, override int64) (cellAllowance, error) {
	if value < 0 {
		return cellAllowance{}, convertError(ConvertBadOption, 0, "The MaxCells option must be a number of cells, 0 or more")
	}
	return newCellAllowance("The conversion made", "MaxCells", value, override), nil
}

func (a *cellAllowance) fits(width int) error {
	if a.uniform {
		if a.limit != math.MaxInt64 && (a.rows+1)*int64(width) > a.limit {
			return a.exceeded()
		}
		return nil
	}
	if int64(width) > a.remaining {
		return a.exceeded()
	}
	return nil
}

func (a *cellAllowance) take(width int) {
	a.rows++
	if a.limit != math.MaxInt64 {
		a.remaining -= int64(width)
	}
}

func (a *cellAllowance) spend(width int) error {
	if err := a.fits(width); err != nil {
		return err
	}
	a.take(width)
	return nil
}

func (a *cellAllowance) exceeded() error {
	return newWorkbookLimitError(fmt.Sprintf("%s more than %d cells. %s", a.subject, a.limit, limitReason(a.option, a.option, a.byDefault)))
}
