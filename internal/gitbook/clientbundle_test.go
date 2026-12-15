package gitbook

import (
	"os"
	"path/filepath"
	"testing"
)

// TestValidateAcceptsTheArchiveTheReaderWrites is the cross-language half of
// the contract.
//
// The reader's own tests and this package's tests can both pass while the two
// disagree: the reader writes JSON by hand, this package decodes it into a Go
// struct, and a field written as a string where an int is expected is legal on
// one side and fatal on the other. That is not hypothetical — the first export
// wrote `"version":"1"` and every upload would have been refused with a decode
// error while the reader's round-trip test stayed green.
//
// testdata/client-bundle.zip is written by MdBundleFixtureTest on the reader
// side. Regenerate it by running that test and copying
// app/build/tmp/bundle-fixture.zip over this file, and commit both.
func TestValidateAcceptsTheArchiveTheReaderWrites(t *testing.T) {
	path := filepath.Join("testdata", "client-bundle.zip")
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatalf("stat fixture: %v", err)
	}

	result, err := Validate(t.Context(), file, info.Size(), DefaultLimits())
	if err != nil {
		t.Fatalf("the reader's own export was refused: %v", err)
	}
	if result.Metadata.Title != "Harness Engineering" {
		t.Errorf("title = %q", result.Metadata.Title)
	}
	if result.Metadata.Author != "Ada Lovelace" {
		t.Errorf("author = %q", result.Metadata.Author)
	}
	if result.Metadata.Chapters != 2 {
		t.Errorf("chapters = %d", result.Metadata.Chapters)
	}
	if result.Metadata.Fingerprint != "0123456789abcdef" {
		t.Errorf("fingerprint = %q", result.Metadata.Fingerprint)
	}
	if result.Metadata.CoverPath != "assets/cover.png" {
		t.Errorf("cover = %q", result.Metadata.CoverPath)
	}
	// A chapter path with a space is the case a hand-written manifest gets
	// wrong, and the one an href has to survive.
	if got := result.Manifest.Chapters[1].Path; got != "Chapter 1.md" {
		t.Errorf("chapter path = %q", got)
	}
}
