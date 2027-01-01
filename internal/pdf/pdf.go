// Package pdf holds the small checks liseur-sync makes on a PDF it stores.
//
// It does not render, extract text or preview: the server only needs to know
// that the bytes are a readable, unencrypted PDF and, best-effort, who wrote
// it and what it is called. Everything here reads positionally and leaves the
// caller's file offset alone.
package pdf

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Limits bounds the work a PDF validation is willing to do.
type Limits struct {
	MaxBytes int64
}

// DefaultLimits is the bound a folder scan applies to one PDF.
func DefaultLimits() Limits { return Limits{MaxBytes: 512 << 20} }

var (
	ErrInvalid   = errors.New("pdf: invalid file")
	ErrEncrypted = errors.New("pdf: encrypted")
	ErrTooLarge  = errors.New("pdf: too large")
)

// maxHeaderOffset is how far into the file the %PDF- signature may sit.
// ISO 32000 asks readers to tolerate up to 1024 bytes of leading bytes so a
// file with a BOM or transport junk still opens; PdfRenderer and every
// desktop viewer do the same.
const maxHeaderOffset = 1024

// Metadata is the small subset of PDF document information liseur-sync needs.
// Fields may be empty; callers fall back to filename-derived values.
type Metadata struct {
	Title  string
	Author string
}

// Result is what a successful validation returns.
type Result struct {
	Metadata Metadata
}

// Validate checks that the file looks like a readable, unencrypted PDF and
// extracts best-effort metadata. It reads positionally and does not disturb
// the caller's file offset.
func Validate(ctx context.Context, file *os.File, size int64, limits Limits) (Result, error) {
	if ctx != nil && ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if limits.MaxBytes > 0 && size > limits.MaxBytes {
		return Result{}, ErrTooLarge
	}
	if size < 8 {
		return Result{}, ErrInvalid
	}
	header := make([]byte, minInt64(size, int64(maxHeaderOffset+len("%PDF-"))))
	if _, err := file.ReadAt(header, 0); err != nil {
		return Result{}, ErrInvalid
	}
	if !bytes.Contains(header, []byte("%PDF-")) {
		return Result{}, ErrInvalid
	}

	// Head and tail windows. Metadata and the trailer live at one end or the
	// other of almost every PDF; a file smaller than a window is read whole.
	head := make([]byte, minInt64(size, 256*1024))
	n, _ := file.ReadAt(head, 0)
	head = head[:n]

	tailSize := minInt64(size, 256*1024)
	tail := make([]byte, tailSize)
	tn, _ := file.ReadAt(tail, size-tailSize)
	tail = tail[:tn]

	if !bytes.Contains(tail, []byte("%%EOF")) && !bytes.Contains(head, []byte("%%EOF")) {
		return Result{}, ErrInvalid
	}
	if looksEncrypted(head, tail) {
		return Result{}, ErrEncrypted
	}
	return Result{Metadata: extractMetadata(head, tail)}, nil
}

// LooksLikePDF reports whether the bytes start with the PDF signature, or
// carry it within the offset every reader tolerates.
func LooksLikePDF(file *os.File, size int64) bool {
	if size < 5 {
		return false
	}
	header := make([]byte, minInt64(size, int64(maxHeaderOffset+len("%PDF-"))))
	if _, err := file.ReadAt(header, 0); err != nil {
		return false
	}
	return bytes.Contains(header, []byte("%PDF-"))
}

// encryptRef matches the Encrypt entry of a trailer dictionary. The value is
// always an indirect reference, so matching the reference rather than the bare
// name avoids rejecting an ordinary document whose text happens to mention
// "/Encrypt" or which carries an /EncryptMetadata-free dictionary.
var encryptRef = regexp.MustCompile(`/Encrypt\s+\d+\s+\d+\s+R\b`)

func looksEncrypted(head, tail []byte) bool {
	return encryptRef.Match(tail) || encryptRef.Match(head)
}

// ---------------------------------------------------------------------------
// Metadata
// ---------------------------------------------------------------------------

var infoRef = regexp.MustCompile(`/Info\s+(\d+)\s+(\d+)\s+R`)

// extractMetadata reads the document information dictionary: first the object
// the trailer names in /Info, then a best-effort scan of the windows.
func extractMetadata(head, tail []byte) Metadata {
	for _, blob := range [][]byte{tail, head} {
		if m := infoRef.FindSubmatch(blob); m != nil {
			if meta, ok := infoObjectMetadata(string(m[1]), string(m[2]), head, tail); ok {
				return meta
			}
		}
	}
	meta := Metadata{}
	for _, blob := range [][]byte{tail, head} {
		text := string(blob)
		if meta.Title == "" {
			meta.Title = cleanPDFText(findStringValue(text, "Title"))
		}
		if meta.Author == "" {
			meta.Author = cleanPDFText(findStringValue(text, "Author"))
		}
		if meta.Title != "" && meta.Author != "" {
			break
		}
	}
	return meta
}

// infoObjectMetadata finds "N M obj ... endobj" and reads Title and Author
// out of that dictionary only, so an outline item called "Chapter 1" is not
// mistaken for the book's title.
func infoObjectMetadata(num, gen string, head, tail []byte) (Metadata, bool) {
	object := regexp.MustCompile(`(?:^|[\s>])` + num + `\s+` + gen + `\s+obj\b`)
	for _, blob := range [][]byte{tail, head} {
		loc := object.FindIndex(blob)
		if loc == nil {
			continue
		}
		body := blob[loc[1]:]
		if end := bytes.Index(body, []byte("endobj")); end >= 0 && end < 64*1024 {
			body = body[:end]
		} else if len(body) > 64*1024 {
			body = body[:64*1024]
		}
		text := string(body)
		meta := Metadata{
			Title:  cleanPDFText(findStringValue(text, "Title")),
			Author: cleanPDFText(findStringValue(text, "Author")),
		}
		if meta.Title != "" || meta.Author != "" {
			return meta, true
		}
	}
	return Metadata{}, false
}

// findStringValue looks for /Key followed by a literal "(…)" or hex "<…>"
// string and returns the decoded bytes. It walks every occurrence because the
// first /Title in a file is often an outline item, not the document's own.
func findStringValue(doc, key string) string {
	token := "/" + key
	from := 0
	for from < len(doc) {
		i := strings.Index(doc[from:], token)
		if i < 0 {
			return ""
		}
		pos := from + i + len(token)
		if pos < len(doc) && !isPDFDelimiter(doc[pos]) {
			from = pos
			continue
		}
		j := pos
		for j < len(doc) && isPDFSpace(doc[j]) {
			j++
		}
		if j >= len(doc) {
			return ""
		}
		var raw []byte
		var ok bool
		switch doc[j] {
		case '(':
			raw, ok = readLiteralString(doc, j)
		case '<':
			if j+1 < len(doc) && doc[j+1] == '<' {
				from = j + 2
				continue
			}
			raw, ok = readHexString(doc, j)
		default:
			from = j
			continue
		}
		if ok {
			if s := decodeTextString(raw); s != "" {
				return s
			}
		}
		from = j + 1
	}
	return ""
}

func isPDFSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '\f', '\x00':
		return true
	}
	return false
}

func isPDFDelimiter(b byte) bool {
	switch b {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return isPDFSpace(b)
}

// readLiteralString parses "(…)" starting at s[start] == '('.
func readLiteralString(s string, start int) ([]byte, bool) {
	var out []byte
	depth := 0
	for i := start; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			i++
			if i >= len(s) {
				return nil, false
			}
			switch e := s[i]; e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '(', ')', '\\':
				out = append(out, e)
			case '\r':
				if i+1 < len(s) && s[i+1] == '\n' {
					i++
				}
			case '\n':
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7'; k++ {
						i++
						v = v*8 + int(s[i]-'0')
					}
					out = append(out, byte(v))
				} else {
					out = append(out, e)
				}
			}
		case '(':
			depth++
			if depth > 1 {
				out = append(out, c)
			}
		case ')':
			depth--
			if depth == 0 {
				return out, true
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
		if len(out) > 4096 {
			return nil, false
		}
	}
	return nil, false
}

// readHexString parses "<…>" hex bytes starting at s[start] == '<'.
func readHexString(s string, start int) ([]byte, bool) {
	end := strings.IndexByte(s[start+1:], '>')
	if end < 0 || end > 8192 {
		return nil, false
	}
	body := s[start+1 : start+1+end]
	body = strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			return r
		}
		return -1
	}, body)
	if len(body) == 0 {
		return nil, false
	}
	if len(body)%2 == 1 {
		body += "0"
	}
	raw, err := hex.DecodeString(body)
	if err != nil {
		return nil, false
	}
	return raw, true
}

// decodeTextString turns a PDF text string into UTF-8: UTF-16 with either BOM
// (what Chinese and other non-Latin documents use), valid UTF-8 as some
// writers emit, and otherwise PDFDocEncoding approximated by Latin-1, which
// agrees with it on ASCII and the accented Latin letters.
func decodeTextString(raw []byte) string {
	raw = bytes.TrimRight(raw, "\x00")
	if len(raw) == 0 {
		return ""
	}
	switch {
	case len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF:
		units := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			units = append(units, uint16(raw[i])<<8|uint16(raw[i+1]))
		}
		return string(utf16.Decode(units))
	case len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE:
		units := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
		}
		return string(utf16.Decode(units))
	}
	if utf8.Valid(raw) && len(raw) > 0 && raw[0] != 0 {
		return string(raw)
	}
	if raw[0] == 0 {
		units := make([]uint16, 0, len(raw)/2)
		for i := 0; i+1 < len(raw); i += 2 {
			units = append(units, uint16(raw[i])<<8|uint16(raw[i+1]))
		}
		return string(utf16.Decode(units))
	}
	var b strings.Builder
	for _, c := range raw {
		b.WriteRune(rune(c))
	}
	return b.String()
}

// cleanPDFText removes control characters and bounds what is stored, so a
// misread byte run cannot become a catalog title or a huge metadata field.
func cleanPDFText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || strings.EqualFold(s, "untitled") {
		return ""
	}
	if utf8.RuneCountInString(s) > 512 {
		runes := []rune(s)
		s = string(runes[:512])
	}
	return s
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
