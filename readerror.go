package xlsx

type ReadErrorCode string

const (
	CodeNotZip        ReadErrorCode = "NOT_ZIP"
	CodeBadZip        ReadErrorCode = "BAD_ZIP"
	CodeBadXLS        ReadErrorCode = "BAD_XLS"
	CodeEncrypted     ReadErrorCode = "ENCRYPTED"
	CodeWrongPassword ReadErrorCode = "WRONG_PASSWORD"
	CodeMissingPart   ReadErrorCode = "MISSING_PART"
	CodeBadXML        ReadErrorCode = "BAD_XML"
	CodeBadValue      ReadErrorCode = "BAD_VALUE"
	CodeLimit         ReadErrorCode = "LIMIT"
	CodeUnsupported   ReadErrorCode = "UNSUPPORTED"
	CodeUnknownSheet  ReadErrorCode = "UNKNOWN_SHEET"
	CodeClosed        ReadErrorCode = "CLOSED"
	CodeIO            ReadErrorCode = "IO"
)

type ReadError struct {
	Code    ReadErrorCode
	Message string
	Err     error
}

func (e *ReadError) Error() string {
	return "xlsx: " + e.Message
}

func (e *ReadError) Unwrap() error {
	return e.Err
}

func readError(code ReadErrorCode, message string) *ReadError {
	return &ReadError{Code: code, Message: message}
}

func readErrorCause(code ReadErrorCode, message string, cause error) *ReadError {
	return &ReadError{Code: code, Message: message, Err: cause}
}
