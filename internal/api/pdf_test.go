//go:build unix

package api

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/chmouel/liseur-sync/internal/store"
)

func minimalPDF(title, author string) []byte {
	return []byte("%PDF-1.4\n1 0 obj\n<< /Title (" + title + ") /Author (" + author + ") >>\nendobj\n%%EOF\n")
}

// A PDF is a first-class catalog publication: upload accepted, listed with
// its own media type, downloadable with that type, and refused by the web
// reader (no preview).
func TestUploadPDFCataloguesAndDownloads(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	upload := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)

	body := minimalPDF("Sync Test PDF", "Tester")
	resp, got := f.upload(t, upload, "sync-test.pdf", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%v)", resp.StatusCode, got)
	}
	bookID := got["book_id"].(string)
	book, err := f.st.CatalogBookByID(t.Context(), "", bookID)
	if err != nil {
		t.Fatal(err)
	}
	if book.MediaType != "application/pdf" {
		t.Fatalf("media type = %q, want application/pdf", book.MediaType)
	}
	if book.Title != "Sync Test PDF" {
		t.Fatalf("title = %q", book.Title)
	}
	if !strings.HasSuffix(book.RelativePath, ".pdf") {
		t.Fatalf("relative path = %q, want a .pdf file", book.RelativePath)
	}

	read := f.mintToken(t, f.user.ID, store.ScopeLibraryRead)
	dl, raw := f.get(t, "/v1/books/"+bookID+"/download", read)
	if dl.StatusCode != http.StatusOK {
		t.Fatalf("download: %d %s", dl.StatusCode, raw)
	}
	if !bytes.Equal(raw, body) {
		t.Fatalf("downloaded %d bytes, uploaded %d", len(raw), len(body))
	}
	if ct := dl.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cd := dl.Header.Get("Content-Disposition"); !strings.Contains(cd, ".pdf") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if dl.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("download did not send nosniff")
	}

	// The browser reader is EPUB-only: a PDF is refused rather than parsed.
	pub, pubBody := f.get(t, "/v1/books/"+bookID+"/publication/manifest.json", read)
	if pub.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("publication: %d %s, want 415", pub.StatusCode, pubBody)
	}
}

func TestUploadRejectsEncryptedPDF(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	upload := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)

	body := []byte("%PDF-1.4\n1 0 obj\n<< /Encrypt 2 0 R >>\nendobj\n%%EOF\n")
	resp, got := f.upload(t, upload, "locked.pdf", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (%v)", resp.StatusCode, got)
	}
	if msg, _ := got["error"].(string); !strings.Contains(msg, "encrypted") {
		t.Fatalf("error = %q, want the encrypted verdict", got["error"])
	}
}

func TestOPDSBookEntryUsesStoredMediaType(t *testing.T) {
	epubEntry := opdsBookEntry(store.CatalogBook{ID: "b1", Title: "E", MediaType: "application/epub+zip"}, nil)
	pdfEntry := opdsBookEntry(store.CatalogBook{ID: "b2", Title: "P", MediaType: "application/pdf"}, nil)
	if epubEntry.Links[0].Type != "application/epub+zip" {
		t.Fatalf("epub acquisition type = %q", epubEntry.Links[0].Type)
	}
	if pdfEntry.Links[0].Type != "application/pdf" {
		t.Fatalf("pdf acquisition type = %q", pdfEntry.Links[0].Type)
	}
}
