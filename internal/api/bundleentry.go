package api

import (
	"mime"

	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// isBundleMediaType reports whether a catalog row is a Markdown book bundle.
//
// The media type is the only marker a stored row carries, and it is the
// right one: it is what the validator wrote when it accepted the bytes, so a
// file somebody renamed cannot claim to be a bundle here.
func isBundleMediaType(mediaType string) bool {
	return mediaType == gitbook.MediaType
}

func isPDFMediaType(mediaType string) bool {
	parsed, _, err := mime.ParseMediaType(mediaType)
	if err != nil {
		return false
	}
	return parsed == "application/pdf"
}

// withoutBundles drops Markdown bundles from a page bound for an OPDS feed.
//
// OPDS is how KOReader and CrossPoint browse a library, and neither can open
// a bundle: they would download an archive, fail to parse it, and leave a
// reader with a book that does not open and no explanation. A feed that does
// not offer it is the honest answer until a client exists that can take one.
//
// The catalog API is untouched. Liseur is a client that does understand the
// type, and it browses through /v1/folders rather than through these feeds.
func withoutBundles(books []store.CatalogBook) []store.CatalogBook {
	filtered := books[:0:0]
	for _, book := range books {
		if isBundleMediaType(book.MediaType) {
			continue
		}
		filtered = append(filtered, book)
	}
	return filtered
}
