package xlsx

import "time"

type valueKind uint8

const (
	valueEmpty valueKind = iota
	valueText
	valueNumber
	valueBoolean
	valueDate
)

type Value struct {
	kind   valueKind
	text   string
	number float64
	flag   bool
	moment time.Time
}

func Empty() Value {
	return Value{kind: valueEmpty}
}

func Text(text string) Value {
	return Value{kind: valueText, text: text}
}

func Number(number float64) Value {
	return Value{kind: valueNumber, number: number}
}

func Int(number int64) Value {
	return Value{kind: valueNumber, number: float64(number)}
}

func Bool(flag bool) Value {
	return Value{kind: valueBoolean, flag: flag}
}

func Date(moment time.Time) Value {
	return Value{kind: valueDate, moment: moment}
}
