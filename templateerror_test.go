package xlsx

import (
	"errors"
	"fmt"
	"testing"
)

func TestTemplateErrorCodesHaveTheNpmStrings(t *testing.T) {
	want := map[TemplateErrorCode]string{
		TemplateNoArea: "NO_AREA", TemplateBadArea: "BAD_AREA", TemplateNoKeys: "NO_KEYS",
		TemplateUnknownKeys: "UNKNOWN_KEYS", TemplateUnsupportedFeature: "UNSUPPORTED_FEATURE",
		TemplateMacros: "MACROS", TemplateActiveContent: "ACTIVE_CONTENT",
		TemplateMissingValue: "MISSING_VALUE", TemplateAreaOrder: "AREA_ORDER",
		TemplateTooManyCells: "TOO_MANY_CELLS",
	}
	for code, text := range want {
		if string(code) != text {
			t.Fatalf("%q is not %q", code, text)
		}
	}
}

func TestTemplateErrorMessageHasThePrefixAndErrorsAsFindsIt(t *testing.T) {
	var err error = fmt.Errorf("wrapped: %w", templateError(TemplateNoArea, "No area."))
	var failure *TemplateError
	if !errors.As(err, &failure) || failure.Code != TemplateNoArea {
		t.Fatal(err)
	}
	if failure.Error() != "xlsx: No area." {
		t.Fatalf("got %q", failure.Error())
	}
	var read *ReadError
	if errors.As(err, &read) {
		t.Fatal("a template error must not match ReadError")
	}
}
