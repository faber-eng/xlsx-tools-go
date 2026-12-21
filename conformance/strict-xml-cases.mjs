export const XML_NS = 'http://www.w3.org/XML/1998/namespace'
export const REFERENCE = 'a reference is not valid'
export const LESS_THAN = 'an attribute value has the character <'
export const BRACKETS = 'text has the characters ]]>'
export const HYPHENS = 'a comment has two hyphens together'
export const TARGET = 'a processing instruction has a name that is not valid'
export const NOT_AT_START = 'the XML declaration is not at the start of the part'
export const BAD_DECLARATION = 'the XML declaration is not valid'
export const ENCODING = 'the XML declaration names an encoding that is not UTF-8'
export const NAMESPACE = 'a namespace declaration is not valid'
export const TWICE = 'an element has the same attribute twice'
export const SPACE = 'attributes are not separated by white space'
export const NAME = 'an element or attribute name is not valid'
export const UNBOUND = 'a prefix that is not bound'

export const REFUSED = [
    ['a reference to U+0001 in text', '<a>&#1;</a>', REFERENCE],
    ['a reference to U+0000 in text', '<a>&#0;</a>', REFERENCE],
    ['a reference to U+000B in text', '<a>&#xB;</a>', REFERENCE],
    ['a pair of surrogate references in text', '<a>&#xD83D;&#xDE00;</a>', REFERENCE],
    ['a low surrogate reference in text', '<a>&#xDC00;</a>', REFERENCE],
    ['a reference to U+FFFE in text', '<a>&#xFFFE;</a>', REFERENCE],
    ['a reference above U+10FFFF', '<a>&#x110000;</a>', REFERENCE],
    ['an unknown named reference in text', '<a>&nbsp;</a>', REFERENCE],
    ['a bare ampersand in text', '<a>a & b</a>', REFERENCE],
    ['an empty hex reference', '<a>&#x;</a>', REFERENCE],
    ['a reference to U+0001 in an attribute', '<a x="&#1;"/>', REFERENCE],
    ['a bare ampersand in an attribute', '<a x="a&b"/>', REFERENCE],
    ['a surrogate pair reference in an attribute', '<a x="&#xD83D;&#xDE00;"/>', REFERENCE],
    ['a bad reference in a namespace declaration', '<a xmlns:p="u&#1;"/>', REFERENCE],
    ['< in an attribute value', '<a x="a<b"/>', LESS_THAN],
    ['< in a namespace declaration', '<a xmlns:p="u<v"/>', LESS_THAN],
    [']]> in text', '<a>x]]>y</a>', BRACKETS],
    ['-- inside a comment', '<!-- a -- b -->', HYPHENS],
    ['a comment that ends with --->', '<!-- a --->', HYPHENS],
    ['a processing instruction target that starts with a digit', '<?1a x?>', TARGET],
    ['a processing instruction target with a colon', '<?a:b x?>', TARGET],
    ['a processing instruction target with a bad character', '<?a$b x?>', TARGET],
    ['a processing instruction with no target', '<? x?>', TARGET],
    ['a processing instruction target XML in upper case', '<?XML version="1.0"?>', TARGET],
    ['an XML declaration after the start', '<?xml version="1.0"?>', NOT_AT_START],
    ['an empty prefix binding', '<a xmlns:p=""/>', NAMESPACE],
    ['a declaration of the prefix xmlns', '<a xmlns:xmlns="u"/>', NAMESPACE],
    ['the prefix xml bound to another URI', '<a xmlns:xml="u"/>', NAMESPACE],
    ['another prefix bound to the XML namespace', `<a xmlns:p="${XML_NS}"/>`, NAMESPACE],
    ['another prefix bound to the XML namespace with a reference', '<a xmlns:p="http://www.w3.org/XML/1998/namespac&#x65;"/>', NAMESPACE],
    ['a prefix bound to the xmlns namespace', '<a xmlns:p="http://www.w3.org/2000/xmlns/"/>', NAMESPACE],
    ['the default namespace bound to the XML namespace', `<a xmlns="${XML_NS}"/>`, NAMESPACE],
    ['two attributes with the same expanded name', '<a xmlns:p="u" xmlns:q="u" p:x="1" q:x="2"/>', TWICE],
    ['xml:lang and a prefix bound to the XML namespace through another name', '<a xmlns:p="u" p:x="1" xml:x="2" xmlns:q="u" q:x="3"/>', TWICE],
    ['no white space between attributes', '<a x="1"y="2"/>', SPACE],
    ['no white space after a namespace declaration', '<a xmlns:p="u"p:x="1"/>', SPACE],
    ['U+00D7 in an element name', '<a\u00d7b/>', NAME],
    ['$ in an element name', '<a$b/>', NAME],
    ['$ after the colon of an element name', '<a:b$c xmlns:a="u"/>', NAME],
    ['U+00B7 at the start of an element name', '<\u00b7a/>', NAME],
    ['U+0300 at the start of an attribute name', '<a \u0300b="1"/>', NAME],
    ['U+F0000 in an element name', '<a\udb80\udc00/>', NAME],
    ['the prefix xmlns on an element', '<xmlns:a/>', UNBOUND]
]

export const DECLARATIONS = [
    ['version 1. without digits', '<?xml version="1."?>', BAD_DECLARATION],
    ['version 2.0', '<?xml version="2.0"?>', BAD_DECLARATION],
    ['encoding before version', '<?xml encoding="UTF-8" version="1.0"?>', BAD_DECLARATION],
    ['an encoding name with a space', '<?xml version="1.0" encoding="UTF 8"?>', BAD_DECLARATION],
    ['an encoding name that starts with a digit', '<?xml version="1.0" encoding="8bit"?>', BAD_DECLARATION],
    ['standalone maybe', '<?xml version="1.0" standalone="maybe"?>', BAD_DECLARATION],
    ['no white space before version', '<?xmlversion="1.0"?>', TARGET],
    ['a declaration with no version', '<?xml?>', BAD_DECLARATION],
    ['white space before the declaration', ' <?xml version="1.0"?>', NOT_AT_START],
    ['a comment before the declaration', '<!-- c --><?xml version="1.0"?>', NOT_AT_START],
    ['encoding UTF-16', '<?xml version="1.0" encoding="UTF-16"?>', ENCODING],
    ['encoding ISO-8859-1', '<?xml version="1.0" encoding="ISO-8859-1"?>', ENCODING],
    ['encoding windows-1252 in single quotes', "<?xml version='1.0' encoding='windows-1252'?>", ENCODING]
]

export const ACCEPTED = [
    ['a processing instruction xml-stylesheet', '<?xml-stylesheet href="a.xsl"?>'],
    ['a processing instruction with no data', '<?pi?>'],
    ['the prefix xml bound to its own URI', `<a xmlns:xml="${XML_NS}" xml:lang="en"/>`],
    ['the empty comment', '<!---->'],
    ['a comment with a single hyphen', '<!-- a - b -->'],
    ['a comment that starts with ->', '<!---> x -->'],
    [']]> in an attribute value', '<a x="]]>"/>'],
    ['& and < inside a comment', '<!-- a & b < c -->'],
    ['& inside a processing instruction', '<?pi a & b?>'],
    ['& inside CDATA', '<a><![CDATA[a & b < c]]></a>'],
    ['the references of tab, line feed and carriage return', '<a x="&#9;&#xA;&#xD;">&#9;&#xa;&#13;</a>'],
    ['references at the ends of the ranges', '<a>&#x20;&#xD7FF;&#xE000;&#xFFFD;&#x10000;&#x10FFFF;</a>'],
    ['the five named references', '<a x="&amp;&lt;&gt;&quot;&apos;">&amp;&lt;&gt;&quot;&apos;</a>'],
    ['> in text and in an attribute value', '<a x=">">a > b</a>'],
    ['the default namespace undeclared', '<a xmlns=""/>'],
    ['two prefixes with different URIs and the same local name', '<a xmlns:p="u" xmlns:q="v" p:x="1" q:x="2" x="3"/>'],
    ['the same local name with and without a prefix', '<a xmlns:p="u" p:x="1" x="2"/>'],
    ['a prefix bound again in a child', '<a xmlns:p="u"><b xmlns:p="v" p:x="1"/></a>'],
    ['white space around the equals sign', '<a x \t=\r\n "1"/>'],
    ['names with characters above U+007F', '<\u00e9t\u00e9 a\u00b7b="1" \u65e5\u672c="2"><\ud800\udc00/></\u00e9t\u00e9>'],
    ['a name with a combining mark after the first character', '<a\u0300/>']
]

export const DECLARATIONS_ACCEPTED = [
    ['single quotes and white space around the equals sign', "<?xml version = '1.0' encoding = 'utf-8' standalone = 'yes' ?>"],
    ['version 1.1', '<?xml version="1.1"?>'],
    ['encoding UTF-8 in upper case', '<?xml version="1.0" encoding="UTF-8" standalone="no"?>'],
    ['no declaration', ''],
    ['a byte order mark before the declaration', '\ufeff<?xml version="1.0"?>']
]

export const ORDER = [
    ['bad-reference-before-less-than', '<a x="&bad;<"/>'],
    ['less-than-before-bad-reference', '<a x="<&bad;"/>'],
    ['bad-reference-before-brackets', '<a>&bad;]]></a>'],
    ['brackets-before-bad-reference', '<a>]]>&bad;</a>'],
    ['twice-before-bad-reference', '<a x="1" x="&bad;"/>'],
    ['bad-reference-before-missing-space', '<a x="&bad;"y="1"/>'],
    ['less-than-before-missing-space', '<a x="<"y="1"/>'],
    ['missing-space-before-bad-namespace', '<a xmlns:p=""y="1"/>'],
    ['missing-space-before-bad-namespace-split', '<root xmlns:p=""a="1"/>'],
    ['missing-space-before-bad-reference', '<root xmlns:p=""a="&bad;"/>'],
    ['corpus-quotes-in-namespace', '<a xmlns="httpo"emas.openxmlformats.org/spreadsheetml/2006/main"/>'],
    ['bad-reference-in-same-expanded-name', '<a xmlns:p="u" xmlns:q="u" p:x="1" q:x="&bad;"/>'],
    ['bad-reference-after-unbound-prefix', '<a q:x="1" y="&bad;"/>'],
    ['unbound-before-same-expanded-name', '<a z:y="1" xmlns:p="u" xmlns:q="u" p:x="1" q:x="2"/>'],
    ['unbound-before-same-expanded-name-open-tag', '<a z:y="1" xmlns:p="u" xmlns:q="u" p:x="1" q:x="2"></a>'],
    ['prefix-declared-after-use', '<a p:x="1" xmlns:p="u"/>'],
    ['nine-attributes-same-expanded-name', '<a xmlns:p="u" xmlns:q="u" a1="1" a2="1" a3="1" a4="1" a5="1" a6="1" a7="1" p:x="1" q:x="2"/>'],
    ['nine-prefixed-attributes-different-names', '<a xmlns:p="u" xmlns:q="v" p:a="1" p:b="1" p:c="1" p:d="1" p:e="1" p:f="1" p:g="1" p:h="1" q:a="1"/>'],
    ['long-reference-hex', '<a>&#x0000041;</a>'],
    ['long-reference-decimal', '<a>&#00000065;</a>'],
    ['long-reference-attribute', '<a x="&#x0000041;"/>']
]
