package app

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui/editor"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// textEncoding is a character set the editor reads and saves files in.
type textEncoding string

const (
	encUTF8    textEncoding = "UTF-8"
	encGBK     textEncoding = "GBK"
	encGB18030 textEncoding = "GB18030"
)

// textEncodings are the encodings the status bar offers.
var textEncodings = []textEncoding{encUTF8, encGBK, encGB18030}

// utf8BOM is the byte order mark some editors start UTF-8 files with.
var utf8BOM = []byte("\xef\xbb\xbf")

func (e textEncoding) codec() encoding.Encoding {
	switch e {
	case encGBK:
		return simplifiedchinese.GBK
	case encGB18030:
		return simplifiedchinese.GB18030
	}
	return nil
}

// decodedText is a file's text as the editor's buffer is made with it.
type decodedText struct {
	text string // with the file's line endings: \n, \r\n or a lone \r
	bom  bool   // the file starts with UTF-8's byte order mark, which text leaves out
}

// decodeText reads raw in enc. UTF-8 keeps bytes that are not UTF-8 as
// they are, so that a file saves back as it was where it was not edited.
// Line endings stay as the file has them: the buffer keeps each line's
// own, and writes it back when the file is saved (bufferText).
func decodeText(raw []byte, enc textEncoding) decodedText {
	var d decodedText
	if enc == encUTF8 && bytes.HasPrefix(raw, utf8BOM) {
		raw, d.bom = raw[len(utf8BOM):], true
	}
	if codec := enc.codec(); codec != nil {
		// Bytes that are not of the encoding become U+FFFD.
		if out, err := codec.NewDecoder().Bytes(raw); err == nil {
			raw = out
		}
	}
	d.text = string(raw)
	return d
}

// bufferText is the text of buf as its file has it, each line with its
// own line ending, as it is saved.
func bufferText(buf *editor.Buffer) string {
	var b strings.Builder
	buf.WriteTo(&b)
	return b.String()
}

// lineEndings counts the line endings of a text written to it, as the
// buffer's WriteTo writes it: \n, \r\n and lone \r.
type lineEndings struct {
	lf, crlf, cr int
	lastCR       bool // the bytes so far end in \r, which a \n may follow
}

func (e *lineEndings) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	nl, crlf := bytes.Count(p, []byte("\n")), bytes.Count(p, []byte("\r\n"))
	cr := bytes.Count(p, []byte("\r")) - crlf
	if e.lastCR && p[0] == '\n' { // a \r\n split between two writes
		e.cr--
		crlf++
	}
	e.lf += nl - crlf
	e.crlf += crlf
	e.cr += cr
	e.lastCR = p[len(p)-1] == '\r'
	return len(p), nil
}

// only is the ending every line has, \n for a text of one line, and ""
// when the lines do not all end the same way.
func (e lineEndings) only() string {
	switch {
	case e.crlf == 0 && e.cr == 0:
		return "\n"
	case e.lf == 0 && e.cr == 0:
		return "\r\n"
	case e.lf == 0 && e.crlf == 0:
		return "\r"
	}
	return ""
}

// endingName is how the status bar names a line ending, or mixed ones.
func endingName(ending string) string {
	switch ending {
	case "\n":
		return "LF"
	case "\r\n":
		return "CRLF"
	case "\r":
		return "CR"
	}
	return locales.EditorMixedEndings()
}

// unencodableError is a character the encoding a file saves in has not.
type unencodableError struct {
	enc  textEncoding
	char rune
	line int // from 1
}

func (e *unencodableError) Error() string {
	return locales.EditorCannotEncode(e.line, string(e.enc), string(e.char))
}

// encodeText is the bytes of a file of text, its line endings as they
// are, saved in enc.
func encodeText(text string, enc textEncoding, bom bool) ([]byte, error) {
	codec := enc.codec()
	if codec == nil {
		if bom {
			return append(bytes.Clone(utf8BOM), text...), nil
		}
		return []byte(text), nil
	}
	out, err := codec.NewEncoder().Bytes([]byte(text))
	if err == nil {
		return out, nil
	}
	// Say which character it was, and on which line: lines end in \n,
	// \r\n or a lone \r.
	e := codec.NewEncoder()
	line, prev := 1, rune(0)
	for _, r := range text {
		if r == '\r' || r == '\n' && prev != '\r' {
			line++
		}
		prev = r
		if r == utf8.RuneError {
			continue
		}
		if _, err := e.String(string(r)); err != nil {
			return nil, &unencodableError{enc, r, line}
		}
	}
	return nil, errors.Join(errors.New(string(enc)), err)
}

// languageOf is the language of the file p, by its name, or for a
// script without an extension by its #! line; nil for plain text.
func languageOf(p, text string) *editor.Language {
	if l := editor.LanguageFor(p); l != nil {
		return l
	}
	first, _, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(first, "#!") {
		return nil
	}
	fields := strings.Fields(strings.TrimPrefix(first, "#!"))
	if len(fields) == 0 {
		return nil
	}
	prog := fields[0][strings.LastIndex(fields[0], "/")+1:]
	if prog == "env" {
		for _, f := range fields[1:] {
			if !strings.HasPrefix(f, "-") {
				prog = f
				break
			}
		}
	}
	switch {
	case prog == "sh" || prog == "bash" || prog == "zsh" || prog == "ksh" || prog == "dash" || prog == "ash" || prog == "fish":
		return editor.LanguageNamed("Shell")
	case strings.HasPrefix(prog, "python"):
		return editor.LanguageNamed("Python")
	case prog == "ruby", prog == "lua", prog == "php", prog == "node":
		return editor.LanguageNamed(prog)
	}
	return nil
}
