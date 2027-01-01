//go:build unix

package content

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/chmouel/liseur-sync/internal/epub"
)

func writePDFFile(t *testing.T, root, name string, content []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestObservePDFCataloguesMetadata(t *testing.T) {
	root := t.TempDir()
	body := []byte("%PDF-1.4\n1 0 obj\n<< /Title (Deep Work) /Author (Cal Newport) >>\nendobj\n%%EOF\n")
	writePDFFile(t, root, "Deep Work.pdf", body)

	reconciler := &Reconciler{epub: epub.DefaultLimits()}
	obs, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "Deep Work.pdf",
		SizeBytes:    int64(len(body)),
	}, false)
	if err != nil {
		t.Fatalf("readObservedBook: %v", err)
	}
	if !isBook {
		t.Fatal("a PDF was not reported as a book")
	}
	if obs.MediaType != "application/pdf" {
		t.Fatalf("media type = %q", obs.MediaType)
	}
	if obs.Title != "Deep Work" {
		t.Fatalf("title = %q", obs.Title)
	}
	if len(obs.Contributors) != 1 || obs.Contributors[0].Name != "Cal Newport" {
		t.Fatalf("contributors = %+v", obs.Contributors)
	}
	sum := sha256.Sum256(body)
	if obs.ContentSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("digest = %q", obs.ContentSHA256)
	}
	if obs.PartialMD5 == "" {
		t.Fatal("a PDF got no KOReader fingerprint")
	}
	if obs.OriginalFilename != "Deep Work.pdf" {
		t.Fatalf("original filename = %q", obs.OriginalFilename)
	}
}

func TestObservePDFSkipsEncrypted(t *testing.T) {
	root := t.TempDir()
	body := []byte("%PDF-1.4\n1 0 obj\n<< /Encrypt 2 0 R >>\nendobj\n%%EOF\n")
	writePDFFile(t, root, "secret.pdf", body)

	reconciler := &Reconciler{epub: epub.DefaultLimits()}
	_, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "secret.pdf",
		SizeBytes:    int64(len(body)),
	}, false)
	if err != nil {
		t.Fatalf("an encrypted PDF is a content verdict, not a read failure: %v", err)
	}
	if isBook {
		t.Fatal("an encrypted PDF was reported as a book")
	}
}

func TestReadObservedBookFindsPDFUnderAnEPUBName(t *testing.T) {
	root := t.TempDir()
	body := []byte("%PDF-1.4\n1 0 obj\n<< /Title (Named Wrong) >>\nendobj\n%%EOF\n")
	writePDFFile(t, root, "Named Wrong.epub", body)

	reconciler := &Reconciler{epub: epub.DefaultLimits()}
	obs, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "Named Wrong.epub",
		SizeBytes:    int64(len(body)),
	}, false)
	if err != nil {
		t.Fatalf("readObservedBook: %v", err)
	}
	if !isBook {
		t.Fatal("a PDF under an .epub name was not reported as a book")
	}
	if obs.MediaType != "application/pdf" {
		t.Fatalf("media type = %q, want application/pdf", obs.MediaType)
	}
	if obs.OriginalFilename != "Named Wrong.pdf" {
		t.Fatalf("original filename = %q, want a .pdf name", obs.OriginalFilename)
	}
}

func TestScanWatchedRootIncludesPDF(t *testing.T) {
	root := t.TempDir()
	writePDFFile(t, root, "paper.pdf", []byte("%PDF-1.4\n%%EOF\n"))
	writePDFFile(t, root, "plain.txt", []byte("notes"))

	report, err := ScanWatchedRoot(t.Context(), root, ScanLimits{})
	if err != nil {
		t.Fatalf("ScanWatchedRoot: %v", err)
	}
	if len(report.Files) != 1 || report.Files[0].RelativePath != "paper.pdf" {
		t.Fatalf("files = %+v, want the PDF only", report.Files)
	}
}
