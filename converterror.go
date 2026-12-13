package xlsx

import "fmt"

type ConvertErrorCode string

const (
	ConvertBadOption     ConvertErrorCode = "BAD_OPTION"
	ConvertBadCSV        ConvertErrorCode = "BAD_CSV"
	ConvertBadJSON       ConvertErrorCode = "BAD_JSON"
	ConvertBadValue      ConvertErrorCode = "BAD_VALUE"
	ConvertFieldTooLong  ConvertErrorCode = "FIELD_TOO_LONG"
	ConvertTooManyFields ConvertErrorCode = "TOO_MANY_FIELDS"
	ConvertRecordTooBig  ConvertErrorCode = "RECORD_TOO_LARGE"
	ConvertTooDeep       ConvertErrorCode = "TOO_DEEP"
	ConvertUnknownKey    ConvertErrorCode = "UNKNOWN_KEY"
)

type ConvertError struct {
	Code    ConvertErrorCode
	Message string
	Record  int
}

func (e *ConvertError) Error() string {
	return "xlsx: " + e.Message
}

func convertError(code ConvertErrorCode, record int, format string, arguments ...any) *ConvertError {
	return &ConvertError{Code: code, Message: fmt.Sprintf(format, arguments...), Record: record}
}
