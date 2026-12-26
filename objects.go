package xlsx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"
)

const maxExactInteger = 1 << 53

type FormulaValue struct {
	Formula string
	Result  Value
	Array   string
}

type LinkValue struct {
	url  string
	text Value
}

func Formula(text string) FormulaValue {
	return FormulaValue{Formula: text}
}

func (f FormulaValue) WithResult(result Value) FormulaValue {
	f.Result = flatResult(result)
	return f
}

func (f FormulaValue) WithArray(rangeText string) FormulaValue {
	f.Array = rangeText
	return f
}

func (f FormulaValue) Value() Value {
	f.Result = flatResult(f.Result)
	return Value{kind: ValueFormula, detail: &valueDetail{formula: f}}
}

func flatResult(result Value) Value {
	switch {
	case result.kind == ValueFormula:
		return result.detail.formula.Result
	case result.kind == ValueRichText && result.detail.rich.err == nil:
		return Text(result.text)
	}
	return result
}

func Link(url string) LinkValue {
	return LinkValue{url: url}
}

func (l LinkValue) WithText(text Value) LinkValue {
	l.text = text
	return l
}

type ObjectColumn struct {
	Key    string
	Header string
	Type   CellType
	Format string
	Style  Style
	List   []string

	ListFormula string
	ListLastRow int
}

func (w *Writer) WriteObjects(objects []map[string]any, columns ...ObjectColumn) error {
	return w.WriteObjectSeq(slices.Values(objects), columns...)
}

func (w *Writer) WriteObjectSeq(objects iter.Seq[map[string]any], columns ...ObjectColumn) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	if w.closed {
		return errors.New("xlsx: the writer is closed")
	}
	if len(columns) > 0 {
		w.objectColumns = slices.Clone(columns)
		w.recordKeys(w.objectColumns)
		if err := w.writeObjectHeader(); err != nil {
			return err
		}
	}
	var cells []Cell
	for object := range objects {
		if w.objectColumns == nil {
			if len(object) == 0 {
				return nil
			}
			w.objectColumns = columnsFromKeys(object)
			w.recordKeys(w.objectColumns)
			if err := w.writeObjectHeader(); err != nil {
				return err
			}
		}
		w.dataWritten = true
		if cells == nil {
			cells = make([]Cell, len(w.objectColumns))
		}
		if err := w.writeObject(cells, object); err != nil {
			return w.fail(err)
		}
	}
	return w.afterRows()
}

func columnsFromKeys(object map[string]any) []ObjectColumn {
	columns := make([]ObjectColumn, 0, len(object))
	for _, key := range slices.Sorted(maps.Keys(object)) {
		columns = append(columns, ObjectColumn{Key: key})
	}
	return columns
}

func (w *Writer) writeObjectHeader() error {
	if w.headerWritten || w.dataWritten {
		return nil
	}
	w.headerWritten = true
	cells := make([]Cell, len(w.objectColumns))
	for index := range w.objectColumns {
		column := &w.objectColumns[index]
		header := column.Header
		if header == "" {
			header = column.Key
		}
		cells[index] = Cell{Value: Text(header), Type: column.Type, Style: Style{NumberFormat: column.Format}, List: column.List, ListFormula: column.ListFormula, ListLastRow: column.ListLastRow}
	}
	return w.writeHeaderRows([]Row{{Cells: cells}}, w.addRow)
}

func (w *Writer) writeObject(cells []Cell, object map[string]any) error {
	for index := range w.objectColumns {
		column := &w.objectColumns[index]
		cells[index] = Cell{Style: column.Style}
		if err := fillObjectCell(&cells[index], object[column.Key]); err != nil {
			return err
		}
	}
	if err := w.addRow(Row{Cells: cells}); err != nil {
		return err
	}
	return w.afterRows()
}

func fillObjectCell(cell *Cell, raw any) error {
	switch value := raw.(type) {
	case FormulaValue:
		cell.Value = value.Value()
		return nil
	case LinkValue:
		cell.Link = value.url
		cell.Value = value.text
		return nil
	case ImageValue:
		cell.Image = value
		return nil
	}
	plain, err := plainValue(raw)
	cell.Value = plain
	return err
}

func integerValue(number int64) Value {
	if number > maxExactInteger || number < -maxExactInteger {
		return Text(fmt.Sprint(number))
	}
	return Int(number)
}

func plainValue(raw any) (Value, error) {
	switch value := raw.(type) {
	case nil:
		return Empty(), nil
	case string:
		return Text(value), nil
	case bool:
		return Bool(value), nil
	case int:
		return integerValue(int64(value)), nil
	case int64:
		return integerValue(value), nil
	case float64:
		return Number(value), nil
	case time.Time:
		return Date(value), nil
	case Value:
		return value, nil
	}
	return reflectedValue(raw)
}

func reflectedValue(raw any) (Value, error) {
	reflected := reflect.ValueOf(raw)
	switch reflected.Kind() {
	case reflect.Pointer, reflect.Interface:
		if reflected.IsNil() {
			return Empty(), nil
		}
		if stringer, isStringer := raw.(fmt.Stringer); isStringer {
			return Text(stringer.String()), nil
		}
		return plainValue(reflected.Elem().Interface())
	case reflect.String:
		return Text(reflected.String()), nil
	case reflect.Bool:
		return Bool(reflected.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return integerValue(reflected.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if reflected.Uint() > maxExactInteger {
			return Text(fmt.Sprint(reflected.Uint())), nil
		}
		return Int(int64(reflected.Uint())), nil
	case reflect.Float32, reflect.Float64:
		return Number(reflected.Float()), nil
	}
	if stringer, isStringer := raw.(fmt.Stringer); isStringer {
		return Text(stringer.String()), nil
	}
	if _, isNote := raw.(CommentNote); isNote {
		return Empty(), errors.New("xlsx: a comment note needs a value. Use Comment(text).On(value)")
	}
	return jsonValue(raw)
}

func jsonValue(raw any) (Value, error) {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(raw); err != nil {
		return Empty(), fmt.Errorf("xlsx: cannot write the object value: %w", err)
	}
	return Text(strings.TrimSuffix(encoded.String(), "\n")), nil
}
