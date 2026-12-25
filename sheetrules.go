package xlsx

import "time"

type sheetRules struct {
	protection *protectionPlan
	formats    *formatPlan
}

func planSheetRules(options Options) (*sheetRules, error) {
	protection, err := planProtection(options.Protection)
	if err != nil {
		return nil, err
	}
	sheet := "the first sheet"
	if options.SheetName != "" {
		sheet = namedSheet(options.SheetName)
	}
	formats, err := planConditionalFormats(options.ConditionalFormats, locationOrLocal(options.Location), sheet)
	if err != nil {
		return nil, err
	}
	return &sheetRules{protection: protection, formats: formats}, nil
}

func namedSheet(name string) string {
	return `the sheet "` + name + `"`
}

func locationOrLocal(location *time.Location) *time.Location {
	if location == nil {
		return time.Local
	}
	return location
}

func WithProtection(protection SheetProtection) SheetOption {
	return func(settings *sheetSettings) {
		settings.protection = &protection
		settings.hasProtection = true
	}
}

func WithoutProtection() SheetOption {
	return func(settings *sheetSettings) {
		settings.protection = nil
		settings.hasProtection = true
	}
}

func WithConditionalFormats(formats ...ConditionalFormat) SheetOption {
	owned := append([]ConditionalFormat{}, formats...)
	return func(settings *sheetSettings) {
		settings.formats = owned
		settings.hasFormats = true
	}
}

func withSharedRules(rules sheetRules) SheetOption {
	return func(settings *sheetSettings) {
		settings.shared = &rules
	}
}

func (s sheetSettings) inheritRules(layout *sheetLayout, useFallback bool, fallback sheetLayout) {
	switch {
	case s.shared != nil:
		layout.protection, layout.formats = s.shared.protection, s.shared.formats
	case useFallback:
		if !s.hasProtection {
			layout.protection = fallback.protection
		}
		if !s.hasFormats {
			layout.formats = fallback.formats
		}
	}
}

func (s sheetSettings) planRules(layout *sheetLayout, name string, location *time.Location) error {
	if s.hasProtection {
		protection, err := planProtection(s.protection)
		if err != nil {
			return err
		}
		layout.protection = protection
	}
	if s.hasFormats {
		formats, err := planConditionalFormats(s.formats, location, namedSheet(name))
		if err != nil {
			return err
		}
		layout.formats = formats
	}
	return nil
}
