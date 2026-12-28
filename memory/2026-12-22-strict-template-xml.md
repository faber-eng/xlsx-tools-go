# Strict template XML and damaged entries

**Date:** 2026-12-21 · **Version:** 0.18.2 · **npm:** 0.28.7 (`memory/2026-12-22-strict-template-xml.md` of the npm package)

**Context:** The strict scan of the template open accepted XML that a namespace-aware XML 1.0 parser refuses. The fill then copied it into the output. A damaged zip entry with a content error also gave the content error, not `CodeBadZip`.

**Decision:**
- The strict scan (`newStrictXMLScanner`, also the strict rewriter) refuses what a namespace-aware XML 1.0 parser refuses. The readers do not change. All refusals are `CodeBadXML` with the message `<part> is not valid XML: <text>`. The texts are the npm texts.
- New refusals:
  - A reference that is not one of the 5 named references or the number of a character that XML allows. This includes surrogate references, also as a pair.
  - A `<` in an attribute value.
  - `]]>` in text.
  - `--` in a comment.
  - A processing instruction target that is not an NCName, or `xml` in another case.
  - An XML declaration that is not at offset 0 after an optional byte order mark.
  - An XML declaration that is not valid, or that names an encoding other than UTF-8.
  - A namespace declaration with `xmlns:p=""`, the prefix `xmlns`, `xml` bound to another name, or another name bound to the `xml` or `xmlns` name.
  - Two attributes with the same expanded name.
  - No white space between attributes.
  - A name character outside the ranges of XML 1.0 Fifth Edition.
- The scanner decodes the references of a namespace name before it compares the name. This applies to the main namespace too.
- A numeric reference can have at most 6 hexadecimal or 7 decimal digits. XML allows more leading zeros. The corpus has none.
- The scanner waits for 3 bytes before it looks for a byte order mark. Before, a first read of 1 or 2 bytes kept the mark. This happens when `minFill` is small.

**Order of errors:**
- The first problem in byte order wins. Inside one attribute value and inside one text, a bad reference before a `<` or a `]]>` wins over it.
- Inside one attribute the order is as follows. First the check for a name that is twice. Then the value (references and `<` in byte order). Then the white space after the closing quote. Last the namespace declaration.
- Exception: the check of the prefixes and the check of the expanded names run at the end of the start tag. An error in an attribute value of the same tag wins over them.
- The scanner does not look at the character after a closing quote when that quote is the last byte that it has. It waits for more bytes. The result does not depend on where the input is split.

**Damaged entries:**
- A damaged zip entry gives `CodeBadZip`, whatever else is wrong in its data. After a content error, the consumer reads the rest of the entry (`preferDamage` in `entrydamage.go`). A `CodeBadZip` from the rest (CRC-32, smaller than declared, cannot inflate) replaces the content error. Since 2026-12-28, a `CodeLimit` error does not read the rest: a limit is there to stop the work. A damaged file that goes past a limit then gives `CodeLimit` or `CodeBadZip`, and the block size can decide which one.
- Any other end of the rest keeps the content error. This includes `CodeLimit` (the declared size or the inflate budget) and `CodeClosed`.
- Content errors are all `*ReadError` codes except `CodeClosed`, `CodeIO`, `CodeBadZip`, `CodeNotZip`, `CodeEncrypted` and `CodeLimit`, and the `*TemplateError` codes `TemplateNoArea`, `TemplateBadArea`, `TemplateNoKeys`, `TemplateUnsupportedFeature`, `TemplateMacros` and `TemplateActiveContent`. `TemplateMissingValue`, `TemplateAreaOrder` and `TemplateUnknownKeys` and errors that are not from the library never read the rest.
- The library has no `context`. A stop of the caller is the end of the iteration (`errReadStopped`, no read of the rest), or `Workbook.Close` and `Template.Close`. `entryReader.Read` checks the closed flag at each call, so the read of the rest stops at the next block and keeps the content error.
- The consumers with the rule: `scanArchivePart` (every part of the template open), `Workbook.scanPart` and the sheet rows of `readFormatRows`. The fill reads only parts that the open read to their end, so the fill has no such case.
- Each consumer of `entryReader.Read` handles `n > 0` bytes before it handles the error, also with `io.EOF`.

**Fuzz harness:** `strictOutputProblem` checks each changed output part with `strictRulesProblem` (an independent check from the rules above, in `template_strict_rules_support_test.go`), with `encoding/xml` and with the name check. `scrubCharacters` is gone. The fill output cannot have a bad reference, a `<` in an attribute value or a bad processing instruction any more. `withPlainDeclaration` stays: `encoding/xml` refuses version 1.1.
