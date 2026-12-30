package xlsx

import (
	"strconv"
	"time"
)

const maxExactInteger = 1 << 53

type ValueKind uint8

const (
	ValueEmpty ValueKind = iota
	ValueText
	ValueNumber
	ValueBoolean
	ValueDate
	ValueFormula
	ValueRichText
	ValueComment
)

type Value struct {
	kind   ValueKind
	flag   bool
	text   string
	number float64
	moment time.Time
	detail *valueDetail
}

type valueDetail struct {
	formula FormulaValue
	rich    *richText
	comment *commentedValue
}

func Empty() Value {
	return Value{kind: ValueEmpty}
}

func Text(text string) Value {
	return Value{kind: ValueText, text: text}
}

func Number(number float64) Value {
	return Value{kind: ValueNumber, number: number}
}

func Int(number int64) Value {
	if number > maxExactInteger || number < -maxExactInteger {
		return exactInteger(strconv.FormatInt(number, 10))
	}
	return Value{kind: ValueNumber, number: float64(number)}
}

func exactInteger(digits string) Value {
	return Value{kind: ValueText, flag: true, text: digits}
}

func (v *Value) isExactInteger() bool {
	return v.kind == ValueText && v.flag
}

func Bool(flag bool) Value {
	return Value{kind: ValueBoolean, flag: flag}
}

func Date(moment time.Time) Value {
	return Value{kind: ValueDate, moment: moment}
}

func (v Value) Kind() ValueKind {
	return v.kind
}

func (v Value) IsEmpty() bool {
	return v.kind == ValueEmpty
}

func (v Value) AsText() (string, bool) {
	return v.text, v.kind == ValueText || v.kind == ValueRichText
}

func (v Value) AsNumber() (float64, bool) {
	return v.number, v.kind == ValueNumber
}

func (v Value) AsBool() (bool, bool) {
	return v.flag, v.kind == ValueBoolean
}

func (v Value) AsTime() (time.Time, bool) {
	return v.moment, v.kind == ValueDate
}

func (v Value) AsFormula() (FormulaValue, bool) {
	if v.kind != ValueFormula {
		return FormulaValue{}, false
	}
	return v.detail.formula, true
}
