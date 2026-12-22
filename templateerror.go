package xlsx

type TemplateErrorCode string

const (
	TemplateNoArea             TemplateErrorCode = "NO_AREA"
	TemplateBadArea            TemplateErrorCode = "BAD_AREA"
	TemplateNoKeys             TemplateErrorCode = "NO_KEYS"
	TemplateUnknownKeys        TemplateErrorCode = "UNKNOWN_KEYS"
	TemplateUnsupportedFeature TemplateErrorCode = "UNSUPPORTED_FEATURE"
	TemplateMacros             TemplateErrorCode = "MACROS"
	TemplateActiveContent      TemplateErrorCode = "ACTIVE_CONTENT"
	TemplateMissingValue       TemplateErrorCode = "MISSING_VALUE"
	TemplateAreaOrder          TemplateErrorCode = "AREA_ORDER"
	TemplateTooManyCells       TemplateErrorCode = "TOO_MANY_CELLS"
)

type TemplateError struct {
	Code    TemplateErrorCode
	Message string
}

func (e *TemplateError) Error() string {
	return "xlsx: " + e.Message
}

func templateError(code TemplateErrorCode, message string) *TemplateError {
	return &TemplateError{Code: code, Message: message}
}
