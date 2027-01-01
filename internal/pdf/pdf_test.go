package pdf

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, name string, content []byte) (*os.File, int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return f, info.Size()
}

func TestValidateMinimalPDF(t *testing.T) {
	content := []byte("%PDF-1.4\n1 0 obj\n<< /Title (Hello PDF) /Author (Tester) >>\nendobj\n%%EOF\n")
	f, size := writeTemp(t, "test.pdf", content)
	res, err := Validate(context.Background(), f, size, DefaultLimits())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if res.Metadata.Title != "Hello PDF" {
		t.Fatalf("title = %q", res.Metadata.Title)
	}
	if res.Metadata.Author != "Tester" {
		t.Fatalf("author = %q", res.Metadata.Author)
	}
}

func TestValidateRejectsEncryptedPDF(t *testing.T) {
	content := []byte("%PDF-1.4\n1 0 obj\n<< /Encrypt 2 0 R >>\nendobj\n%%EOF\n")
	f, size := writeTemp(t, "enc.pdf", content)
	_, err := Validate(context.Background(), f, size, DefaultLimits())
	if err != ErrEncrypted {
		t.Fatalf("err = %v, want ErrEncrypted", err)
	}
}

// A file may carry up to 1024 bytes before %PDF- (BOM, transport junk); every
// real viewer, including Android's PdfRenderer, opens such a file.
func TestValidateAcceptsHeaderWithinTolerance(t *testing.T) {
	content := append([]byte(strings.Repeat(" ", 100)), []byte("%PDF-1.4\n%%EOF\n")...)
	f, size := writeTemp(t, "bom.pdf", content)
	if _, err := Validate(context.Background(), f, size, DefaultLimits()); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !LooksLikePDF(f, size) {
		t.Fatal("LooksLikePDF rejected a header inside the tolerated offset")
	}
}

// /EncryptMetadata must not be mistaken for an encrypted document: the
// Encrypt entry is always an indirect reference.
func TestEncryptMetadataIsNotAnEncryptedDocument(t *testing.T) {
	content := []byte("%PDF-1.4\n1 0 obj\n<< /Title (Plain) /EncryptMetadata false >>\nendobj\n%%EOF\n")
	f, size := writeTemp(t, "plain.pdf", content)
	res, err := Validate(context.Background(), f, size, DefaultLimits())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if res.Metadata.Title != "Plain" {
		t.Fatalf("title = %q", res.Metadata.Title)
	}
}

func TestMetadataDecodesUTF16AndEscapedStrings(t *testing.T) {
	// Hex string FEFF => UTF-16BE "你好" (4F60 597D).
	hexTitle := []byte("%PDF-1.4\n1 0 obj\n<< /Title <FEFF4F60597D> /Author (Ada \\(Lovelace\\) By) >>\nendobj\n%%EOF\n")
	f, size := writeTemp(t, "hex.pdf", hexTitle)
	res, err := Validate(context.Background(), f, size, DefaultLimits())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if res.Metadata.Title != "你好" {
		t.Fatalf("title = %q, want 你好", res.Metadata.Title)
	}
	if res.Metadata.Author != "Ada (Lovelace) By" {
		t.Fatalf("author = %q", res.Metadata.Author)
	}
}

// The trailer names the document information dictionary; an outline item
// called "Chapter 1" must not become the book's title.
func TestMetadataPrefersTheInfoObject(t *testing.T) {
	content := []byte("%PDF-1.4\n" +
		"2 0 obj\n<< /Title (Chapter 1) >>\nendobj\n" +
		"5 0 obj\n<< /Title (Real Book Title) /Author (Real Author) >>\nendobj\n" +
		"trailer\n<< /Info 5 0 R >>\n%%EOF\n")
	f, size := writeTemp(t, "info.pdf", content)
	res, err := Validate(context.Background(), f, size, DefaultLimits())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if res.Metadata.Title != "Real Book Title" {
		t.Fatalf("title = %q, want the Info dictionary title", res.Metadata.Title)
	}
	if res.Metadata.Author != "Real Author" {
		t.Fatalf("author = %q", res.Metadata.Author)
	}
}

func TestValidateRejectsTooLarge(t *testing.T) {
	content := []byte("%PDF-1.4\n%%EOF\n")
	f, size := writeTemp(t, "big.pdf", content)
	if _, err := Validate(context.Background(), f, size, Limits{MaxBytes: 4}); err != ErrTooLarge {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestValidateRejectsGarbage(t *testing.T) {
	f, size := writeTemp(t, "x.pdf", []byte("not a pdf at all"))
	if _, err := Validate(context.Background(), f, size, DefaultLimits()); err != ErrInvalid {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}
