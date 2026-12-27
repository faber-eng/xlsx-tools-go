package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync/atomic"
)

const (
	maxODSMediaTypeBytes = 1024
	odsDeclarationBytes  = 1024
	oldOpenOfficeType    = "application/vnd.sun.xml."
	odsEncryptedMessage  = "The .ods file is encrypted. The reader cannot open it, with or without a password."
)

var (
	openDocumentTypePattern = regexp.MustCompile(`^application/(?:x-)?vnd\.oasis\.opendocument\.`)
	odsEncodingPattern      = regexp.MustCompile(`^<\?xml[ \t\r\n][^>]*?[ \t\r\n]encoding[ \t\r\n]*=[ \t\r\n]*(?:"([^">]*)"|'([^'>]*)')`)
)

type odsContent struct {
	entry  zipEntry
	sheets []odsSheet
	scope  *namespaceScope
	styles *odsStyleTable
}

func isODSSpreadsheetType(mediaType string) bool {
	switch mediaType {
	case "application/vnd.oasis.opendocument.spreadsheet",
		"application/vnd.oasis.opendocument.spreadsheet-template",
		"application/x-vnd.oasis.opendocument.spreadsheet",
		"application/x-vnd.oasis.opendocument.spreadsheet-template":
		return true
	}
	return false
}

func findODSContent(archive *zipArchive, closed *atomic.Bool) (zipEntry, bool, error) {
	mediaType, err := odsMediaType(archive, closed)
	if err != nil {
		return zipEntry{}, false, err
	}
	isSpreadsheet := isODSSpreadsheetType(mediaType)
	if !isSpreadsheet {
		if openDocumentTypePattern.MatchString(mediaType) {
			runes := []rune(mediaType)
			return zipEntry{}, false, odsNotSpreadsheetError(string(runes[:min(len(runes), maxODSTypeInMessageChars)]))
		}
		if strings.HasPrefix(mediaType, oldOpenOfficeType) {
			return zipEntry{}, false, readError(CodeUnsupported, "The file is an OpenOffice.org 1.x file. Open it in LibreOffice and save it as .ods.")
		}
		if _, found := archive.find("_rels/.rels"); found {
			return zipEntry{}, false, nil
		}
	}
	content, found := archive.find(odsContentPart)
	if !found {
		if !isSpreadsheet {
			return zipEntry{}, false, nil
		}
		if _, encrypted := archive.find("encrypted-package"); encrypted {
			return zipEntry{}, false, readError(CodeEncrypted, odsEncryptedMessage)
		}
		return zipEntry{}, false, readError(CodeMissingPart, fmt.Sprintf("The .ods file has no %s part", odsContentPart))
	}
	encrypted := content.encrypted
	if !encrypted && content.method == 0 {
		if encrypted, err = odsManifestSaysEncrypted(archive, closed); err != nil {
			return zipEntry{}, false, err
		}
	}
	if encrypted {
		return zipEntry{}, false, readError(CodeEncrypted, odsEncryptedMessage)
	}
	return content, true, nil
}

func ignoreReadError(err error) error {
	var failure *ReadError
	if errors.As(err, &failure) {
		return nil
	}
	return err
}

func odsMediaType(archive *zipArchive, closed *atomic.Bool) (string, error) {
	entry, found := archive.find("mimetype")
	if !found || entry.size > maxODSMediaTypeBytes {
		return "", nil
	}
	reader, err := archive.open(entry, closed)
	if err != nil {
		return "", ignoreReadError(err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil {
		return "", ignoreReadError(err)
	}
	content = bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})
	start, end := 0, len(content)
	for start < end && isXMLSpace(content[start]) {
		start++
	}
	for end > start && isXMLSpace(content[end-1]) {
		end--
	}
	return strings.ToLower(latin1Text(content[start:end])), nil
}

type odsManifestHandler struct {
	encrypted bool
	inContent bool
}

func (h *odsManifestHandler) wantsText() bool {
	return false
}

func (h *odsManifestHandler) text(_ []byte) error {
	return nil
}

func (h *odsManifestHandler) open(name []byte, attributes *xmlAttributes) error {
	switch string(name) {
	case "file-entry":
		path, _ := attributes.get("full-path")
		h.inContent = string(path) == odsContentPart
	case "encryption-data":
		if h.inContent {
			h.encrypted = true
			return errReadStopped
		}
	}
	return nil
}

func (h *odsManifestHandler) close(name []byte) error {
	if h.inContent && string(name) == "file-entry" {
		return errReadStopped
	}
	return nil
}

type quietEndReader struct {
	inner io.Reader
}

func (r quietEndReader) Read(buffer []byte) (int, error) {
	count, err := r.inner.Read(buffer)
	if err != nil {
		err = io.EOF
	}
	return count, err
}

func odsManifestSaysEncrypted(archive *zipArchive, closed *atomic.Bool) (bool, error) {
	entry, found := archive.find("META-INF/manifest.xml")
	if !found {
		return false, nil
	}
	reader, err := archive.open(entry, closed)
	if err != nil {
		return false, ignoreReadError(err)
	}
	defer reader.Close()
	handler := &odsManifestHandler{}
	scanner := newOffsetXMLScanner(handler, entry.name, 0, appendUTF8Replacing)
	scanner.hintSize(int64(min(entry.size, xmlBlockBytes)))
	scanner.minFill = 1
	if err := scanner.scan(quietEndReader{reader}); err != nil && !errors.Is(err, errReadStopped) {
		return handler.encrypted, ignoreReadError(err)
	}
	return handler.encrypted, nil
}

func odsEncodingError(part, label string) error {
	return readError(CodeUnsupported, fmt.Sprintf("%s uses the encoding \"%s\". The reader opens .ods files in UTF-8.", part, label))
}

func checkODSEncoding(part string, head []byte) (int, error) {
	if len(head) >= 2 && (head[0] == 0xff && head[1] == 0xfe || head[0] == 0xfe && head[1] == 0xff) {
		return 0, odsEncodingError(part, "UTF-16")
	}
	mark := 0
	if len(head) >= 3 && head[0] == 0xef && head[1] == 0xbb && head[2] == 0xbf {
		mark = 3
	}
	match := odsEncodingPattern.FindSubmatch(head[mark:max(mark, min(len(head), odsDeclarationBytes))])
	if match == nil {
		return mark, nil
	}
	label := match[1]
	if label == nil {
		label = match[2]
	}
	if bytes.EqualFold(label, []byte("utf-8")) || bytes.EqualFold(label, []byte("us-ascii")) {
		return mark, nil
	}
	return 0, odsEncodingError(part, latin1Text(label[:min(len(label), maxODSTypeInMessageChars)]))
}

type odsNULReader struct {
	inner io.Reader
	part  string
}

func (r odsNULReader) Read(buffer []byte) (int, error) {
	count, err := r.inner.Read(buffer)
	if bytes.IndexByte(buffer[:count], 0) >= 0 {
		return 0, readError(CodeBadXML, r.part+" is not valid XML: "+nulCharacterMessage)
	}
	return count, err
}

func readODSIndex(archive *zipArchive, entry zipEntry, closed *atomic.Bool) (odsContent, error) {
	reader, err := archive.open(entry, closed)
	if err != nil {
		return odsContent{}, err
	}
	defer reader.Close()
	handler := newODSIndexHandler()
	err = scanODSPart(reader, entry.size, odsContentPart, handler, func(scanner *namespaceScanner) { handler.scanner = scanner })
	if err == nil {
		err = handler.finish()
	}
	if err != nil {
		return odsContent{}, preferDamage(reader, err)
	}
	return odsContent{entry: entry, sheets: handler.sheets, scope: handler.scope, styles: handler.cellStyles}, nil
}

func scanODSPart(reader io.Reader, size uint64, part string, handler namespaceHandler, attach func(*namespaceScanner)) error {
	head := make([]byte, odsDeclarationBytes)
	count, err := io.ReadFull(reader, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return err
	}
	head = head[:count]
	mark, err := checkODSEncoding(part, head)
	if err != nil {
		return err
	}
	scanner, err := newNamespaceScanner(handler, part, odsNamespaces, int64(mark), nil)
	if err != nil {
		return err
	}
	attach(scanner)
	scanner.hintSize(int64(min(size, xmlBlockBytes)))
	return scanner.scan(odsNULReader{inner: io.MultiReader(bytes.NewReader(head[mark:]), reader), part: part})
}
