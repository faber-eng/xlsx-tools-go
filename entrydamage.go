package xlsx

import "errors"

func isContentError(err error) bool {
	var readFailure *ReadError
	if errors.As(err, &readFailure) {
		switch readFailure.Code {
		case CodeClosed, CodeIO, CodeBadZip, CodeNotZip, CodeEncrypted, CodeLimit:
			return false
		}
		return true
	}
	var templateFailure *TemplateError
	if errors.As(err, &templateFailure) {
		switch templateFailure.Code {
		case TemplateNoArea, TemplateBadArea, TemplateNoKeys, TemplateUnsupportedFeature, TemplateMacros, TemplateActiveContent:
			return true
		}
	}
	return false
}

func preferDamage(reader *entryReader, failure error) error {
	if !isContentError(failure) {
		return failure
	}
	block := make([]byte, drainBlockBytes)
	emptyReads := 0
	for {
		count, err := reader.Read(block)
		if err == nil {
			if count > 0 {
				emptyReads = 0
				continue
			}
			emptyReads++
			if emptyReads > maxEmptyXMLReads {
				return failure
			}
			continue
		}
		var damage *ReadError
		if errors.As(err, &damage) && damage.Code == CodeBadZip {
			return err
		}
		return failure
	}
}
