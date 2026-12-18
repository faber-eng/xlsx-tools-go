package xlsx

import (
	"bytes"
	"compress/flate"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	htmlEntityCount        = 2231
	maxLegacyReferenceName = 6
)

var htmlNamedReferences = sync.OnceValue(buildHTMLReferences)

func buildHTMLReferences() map[string]string {
	payload, err := io.ReadAll(flate.NewReader(strings.NewReader(deflatedHTMLEntities)))
	if err != nil {
		panic("xlsx: the HTML entity table is damaged")
	}
	references := make(map[string]string, htmlEntityCount)
	for len(payload) > 0 {
		line := payload
		if end := bytes.IndexByte(payload, '\n'); end >= 0 {
			line = payload[:end]
			payload = payload[end+1:]
		} else {
			payload = nil
		}
		equals := bytes.IndexByte(line, '=')
		var text []byte
		rest := line[equals+1:]
		for len(rest) > 0 {
			part := rest
			if comma := bytes.IndexByte(rest, ','); comma >= 0 {
				part = rest[:comma]
				rest = rest[comma+1:]
			} else {
				rest = nil
			}
			codePoint, err := strconv.Atoi(string(part))
			if err != nil {
				panic("xlsx: the HTML entity table is damaged")
			}
			text = utf8.AppendRune(text, rune(codePoint))
		}
		references[string(line[:equals])] = string(text)
	}
	return references
}
