package inbound_emails //nolint:revive // Established package-path style in this repo.

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/qlustered/qctl/internal/terminal"
)

// UntrustedTextMaxRunes is how many runes of a value UntrustedEmailText keeps.
const UntrustedTextMaxRunes = 200

// UntrustedEmailText renders one field taken from an email (a subject,
// address, display name, header id or file name) for text output: runs of
// line breaks and tabs become one space, the value is cut to
// UntrustedTextMaxRunes runes, Go-quoted, and passed through
// terminal.Sanitize. A cut value ends with "…" after the closing quote.
func UntrustedEmailText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	runes, cut, inBreak := 0, false, false
	for _, r := range s {
		if isLineBreakOrTab(r) {
			if inBreak {
				continue
			}
			inBreak = true
			r = ' '
		} else {
			inBreak = false
		}
		if runes == UntrustedTextMaxRunes {
			cut = true
			break
		}
		b.WriteRune(r)
		runes++
	}
	out := terminal.Sanitize(strconv.Quote(b.String()))
	if cut {
		out += "…"
	}
	return out
}

// EscapeUnprintable replaces each rune strconv.IsPrint rejects with its Go
// escape (`\u200b`, `\U000e0041`, `\n`), so zero-width, tag, format and
// control characters show as text.
func EscapeUnprintable(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if strconv.IsPrint(r) {
			b.WriteRune(r)
			continue
		}
		q := strconv.QuoteRune(r)
		b.WriteString(q[1 : len(q)-1])
	}
	return b.String()
}

// EscapeUnprintableJSON returns the JSON document encoded with each rune from
// U+007F up that strconv.IsPrint rejects written as a \uXXXX escape, or as a
// surrogate pair of them above U+FFFF. Outside its strings a JSON document is
// ASCII, so the result decodes to the same value.
func EscapeUnprintableJSON(encoded []byte) []byte {
	out := make([]byte, 0, len(encoded))
	for i := 0; i < len(encoded); {
		r, size := utf8.DecodeRune(encoded[i:])
		switch {
		case r < 0x7f || (r == utf8.RuneError && size == 1) || strconv.IsPrint(r):
			out = append(out, encoded[i:i+size]...)
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			out = fmt.Appendf(out, `\u%04x\u%04x`, hi, lo)
		default:
			out = fmt.Appendf(out, `\u%04x`, r)
		}
		i += size
	}
	return out
}

// WriteJSON writes v to w as JSON indented by two spaces and passed through
// EscapeUnprintableJSON, followed by a newline.
func WriteJSON(w io.Writer, v any) error {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(EscapeUnprintableJSON(encoded), '\n'))
	return err
}

func isLineBreakOrTab(r rune) bool {
	switch r {
	case '\n', '\r', '\t', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}
