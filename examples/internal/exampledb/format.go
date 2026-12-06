package exampledb

import "strconv"

const (
	NegativeColor = "#c82333"
	DefaultColor  = "#000000"
)

func FormatFixed(value float64) string {
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func FormatPlain(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func AmountColor(value float64) string {
	if value < 0 {
		return NegativeColor
	}
	return DefaultColor
}
