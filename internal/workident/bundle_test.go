package workident

import (
	"testing"

	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// TestABundleIsIdentifiedByItsBytesAlone is the rule that keeps two books
// apart: a GitBook whose title matches an EPUB of the same name is still a
// different book, and a title-author alias would fold their reading together.
func TestABundleIsIdentifiedByItsBytesAlone(t *testing.T) {
	book := store.CatalogBook{
		ID:            "book",
		Status:        store.BookActive,
		ContentSHA256: "9797d5f3aabbccddeeff00112233445566778899aabbccddeeff001122334455",
		PartialMD5:    "1234567890abcdef1234567890abcdef",
		MediaType:     gitbook.MediaType,
		Title:         "Harness Engineering",
	}
	aliases := ForCatalogBook(book, []store.BookIdentifier{{Value: "legacy-identifier"}}, "Ada Lovelace")
	if len(aliases) != 1 {
		t.Fatalf("aliases = %+v, want only the digest", aliases)
	}
	if aliases[0].Kind != "sha256" {
		t.Fatalf("alias kind = %q, want sha256", aliases[0].Kind)
	}
}

// TestAnEPUBKeepsItsTitleAuthorFallback is the other half: the rule above
// must not have narrowed anything else.
func TestAnEPUBKeepsItsTitleAuthorFallback(t *testing.T) {
	book := store.CatalogBook{
		ID:            "book",
		Status:        store.BookActive,
		ContentSHA256: "9797d5f3aabbccddeeff00112233445566778899aabbccddeeff001122334455",
		MediaType:     "application/epub+zip",
		Title:         "Ancillary Justice",
	}
	aliases := ForCatalogBook(book, nil, "Ann Leckie")
	var kinds []string
	for _, alias := range aliases {
		kinds = append(kinds, alias.Kind)
	}
	for _, kind := range kinds {
		if kind == "ta" {
			return
		}
	}
	t.Fatalf("an EPUB lost its title-author alias: %v", kinds)
}
