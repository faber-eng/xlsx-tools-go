package xlsx

const (
	templateDefaultMaxSourceBytes       int64 = 64 << 20
	templateDefaultMaxUncompressedBytes int64 = 256 << 20
)

type TemplateAreaRef struct {
	table  string
	sheet  string
	cell   string
	byCell bool
}

type TemplateOptions struct {
	Sheet              string
	Area               TemplateAreaRef
	AllowActiveContent bool
}

func TableArea(name string) TemplateAreaRef {
	return TemplateAreaRef{table: name}
}

func CellArea(sheet, cell string) TemplateAreaRef {
	return TemplateAreaRef{sheet: sheet, cell: cell, byCell: true}
}

func (r TemplateAreaRef) isZero() bool {
	return r == TemplateAreaRef{}
}

func (r TemplateAreaRef) isTable() bool {
	return r.table != ""
}

func resolveTemplateOpenOptions(options []OpenOption) (openLimits, error) {
	var settings openSettings
	for _, apply := range options {
		apply(&settings)
	}
	withDefaults := make([]OpenOption, 0, len(options)+2)
	withDefaults = append(withDefaults, options...)
	if !settings.hasMaxSource {
		withDefaults = append(withDefaults, WithMaxSourceBytes(templateDefaultMaxSourceBytes))
	}
	if !settings.hasMaxUncompressed {
		withDefaults = append(withDefaults, WithMaxUncompressedBytes(templateDefaultMaxUncompressedBytes))
	}
	return resolveOpenOptions(withDefaults)
}
