package workident

import (
	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// isBundleBook reports whether a catalog row is a Markdown book bundle.
//
// A bundle is identified by its digest and by nothing else. The other
// evidence this package collects is either unavailable or misleading for
// one:
//
//   - The KOReader fingerprint is never taken for a bundle, because a ZIP
//     header is short and generic and two books could share one.
//   - The title-author fingerprint would be worse than useless. A GitBook
//     about Kubernetes and an EPUB of the same name are different books with
//     different bytes, and folding them into one work would move one reader's
//     position into the other's file.
//
// So a bundle gets one alias, its SHA-256, and a resolve can only ever match
// bytes it already holds.
func isBundleBook(book store.CatalogBook) bool {
	return book.MediaType == gitbook.MediaType
}
