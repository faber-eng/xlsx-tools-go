# Third-party notices

## WHATWG Encoding Standard

The tables in `legacytables.go` come from the index files of the WHATWG Encoding Standard: `index-jis0208.txt`, `index-jis0212.txt`, `index-gb18030.txt`, `index-gb18030-ranges.txt`, `index-big5.txt`, `index-euc-kr.txt`, `index-windows-1250.txt` to `index-windows-1258.txt`, `index-windows-874.txt`, `index-ibm866.txt`, `index-iso-8859-2.txt` to `index-iso-8859-16.txt` (without 9 and 11), `index-koi8-r.txt`, `index-koi8-u.txt`, `index-macintosh.txt` and `index-x-mac-cyrillic.txt`.

Source: https://encoding.spec.whatwg.org/

The decoders in `legacydecoder.go` follow the algorithms of the standard.

The standard is licensed under the Creative Commons Attribution 4.0 International License. The parts that are in source code are licensed under the BSD 3-Clause License. The full text is at https://github.com/whatwg/encoding/blob/main/LICENSE.

Copyright (c) WHATWG (Apple, Google, Mozilla, Microsoft).

BSD 3-Clause License

Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright notice, this list of conditions and the following disclaimer in the documentation and/or other materials provided with the distribution.

3. Neither the name of the copyright holder nor the names of its contributors may be used to endorse or promote products derived from this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

## WHATWG HTML Standard

`htmlentitytable.go` comes from `entities.json` of the WHATWG HTML Standard, https://html.spec.whatwg.org/entities.json. The npm package `@faber-eng/xlsx-tools` makes `encoding-tables/html-entities.bin` from this file, and `tools/genhtmlentities` makes the Go file from it.

The Creative Commons Attribution 4.0 International License covers the standard. The BSD 3-Clause License above covers the parts in source code.

Copyright (c) WHATWG (Apple, Google, Mozilla, Microsoft).
