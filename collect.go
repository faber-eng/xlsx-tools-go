package xlsx

import (
	"fmt"
	"iter"
)

const (
	DefaultCollectMaxRows = 100000
	MaxCollectRows        = 1048576
)

func Collect[T any](rows iter.Seq2[T, error], maxRows int) ([]T, error) {
	if maxRows == 0 {
		maxRows = DefaultCollectMaxRows
	}
	if maxRows < 0 || maxRows > MaxCollectRows {
		return nil, fmt.Errorf("xlsx: maxRows must be 0 for the default of %d, or a whole number from 1 to %d", DefaultCollectMaxRows, MaxCollectRows)
	}
	var result []T
	for row, err := range rows {
		if err != nil {
			return nil, err
		}
		if len(result) >= maxRows {
			return nil, readError(CodeLimit, fmt.Sprintf("The sheet has more than %d rows. Set the maxRows argument of Collect to a higher value, or use a range loop to read the rows one at a time.", maxRows))
		}
		result = append(result, row)
	}
	return result, nil
}
