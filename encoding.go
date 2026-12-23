package main

// Text in an older encoding. Some journal templates are saved as Windows-1252, where curly
// quotes are single bytes that aren't UTF-8. The editor and XeTeX both need UTF-8, so such a
// file is offered for conversion, and a template's .tex and .bib files are converted as
// they're imported.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const legacyEncoding = "windows-1252"

// legacyText reads b as Windows-1252 when it isn't UTF-8 but is text in that encoding: no NUL,
// no control characters but tab, line breaks and form feed, and no byte the encoding leaves
// undefined. Latin-1 text reads the same way.
func legacyText(b []byte) (string, bool) {
	if utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return "", false
	}
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' && c != '\f' {
			return "", false
		}
	}
	s, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil || bytes.ContainsRune(s, utf8.RuneError) {
		return "", false
	}
	return string(s), true
}

// ConvertToUTF8 rewrites a Windows-1252 text file as UTF-8. expectMod is the Mod from when it
// was read, as for WriteText.
func (a *App) ConvertToUTF8(root, rel string, expectMod int64) (FileText, error) {
	t, err := a.ReadText(root, rel)
	if err != nil {
		return FileText{}, err
	}
	if t.Encoding != legacyEncoding {
		return FileText{}, fmt.Errorf("%s isn't Windows-1252 text", rel)
	}
	full, _ := resolveIn(root, rel)
	b, err := os.ReadFile(full)
	if err != nil {
		return FileText{}, err
	}
	s, ok := legacyText(b)
	if !ok {
		return FileText{}, errors.New("it changed while it was being read")
	}
	return a.WriteText(root, rel, s, expectMod)
}

// importText converts a template's .tex and .bib files from Windows-1252 to UTF-8. Classes,
// packages and styles are left as they are: TeX and BibTeX read those byte by byte.
func importText(rel string, data []byte) ([]byte, bool) {
	l := strings.ToLower(rel)
	if !strings.HasSuffix(l, ".tex") && !strings.HasSuffix(l, ".bib") {
		return data, false
	}
	if s, ok := legacyText(data); ok {
		return []byte(s), true
	}
	return data, false
}
