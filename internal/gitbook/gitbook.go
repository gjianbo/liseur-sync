// Package gitbook validates the Markdown book bundle this server accepts as
// a publication, without extracting it.
//
// A bundle is one ZIP file carrying three things: the GitBook source tree a
// reader imported, the chapter HTML that reader rendered from it, and the
// assets those chapters reference. The server never renders Markdown and
// never parses it for structure. The manifest is the contract and the HTML
// is what a browser page displays.
//
// That split is the point of the format. The reader is the only renderer, so
// a cssSelector recorded on a phone still addresses the same DOM when the
// HTML is served from here; a second renderer on this side would move every
// anchor. It also means a bundle is self-describing: the server needs no
// Markdown library, and a GitBook tree copied in by hand is not a book until
// somebody's reader has exported it (ADR-0023 keeps uploads files, and this
// keeps the file a publication rather than a directory tree).
package gitbook

// Format and FormatVersion name the bundle contract. A bundle that declares
// anything else is not this server's to read: a future version may move
// entries or change what a chapter means, and guessing would catalog a book
// nothing can open.
const (
	Format        = "liseur-gitbook"
	FormatVersion = 1
)

// The four entries a bundle is made of. Paths inside the manifest are
// relative to the directory that owns them, never to the archive root, so a
// chapter says "chapter/03.md" in source/ and "chapter/03.md.html" in html/
// and neither has to spell out which tree it belongs to.
const (
	ManifestEntry = "manifest.json"
	SourceDir     = "source"
	HTMLDir       = "html"
	AssetsDir     = "assets"
)

// SummaryName is the table of contents a GitBook tree may carry.
//
// It is optional, and the validator does not read it: GitBook builds from a
// SUMMARY.md when one is there and otherwise takes the top level of the
// directory, so a book whose owner never wrote one still exports, still has
// chapters, and still opens. What tells this server which chapters a bundle
// has is the manifest, written by the reader that rendered them.
const SummaryName = "SUMMARY.md"

// MediaType is what a catalog row for a bundle carries. It is deliberately
// not application/zip: a client that sees a zip will try to unzip it, and
// this one has to be handed to a reader that knows what to do with the
// manifest.
const MediaType = "application/vnd.liseur.gitbook+zip"

// Manifest is the bundle's own description of itself.
//
// It is written by the exporting reader and read by this server; nothing
// here is inferred. Title and author are the reader's answer, not a guess
// from filenames, because the reader already resolved them from book.json
// and the SUMMARY the way its shelf does — a second implementation here
// would disagree with it eventually.
type Manifest struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	// Renderer names the renderer that produced the HTML. It is carried so a
	// reader can tell whether an anchor it holds was made against this DOM;
	// the server only records it.
	Renderer string `json:"renderer,omitempty"`
	// SourceFingerprint is the hash of the source tree the reader computed
	// over paths and bytes. Two devices that imported the same tree produce
	// the same value, which is what lets one of them adopt a book the other
	// already had instead of minting a second copy.
	SourceFingerprint string `json:"source_fingerprint,omitempty"`
	Title             string `json:"title,omitempty"`
	Author            string `json:"author,omitempty"`
	// Cover is a path relative to assets/, or empty when the book has none.
	Cover    string    `json:"cover,omitempty"`
	Chapters []Chapter `json:"chapters"`
	Assets   []Asset   `json:"assets,omitempty"`
}

// Chapter is one entry of the book's table of contents.
type Chapter struct {
	// Path is relative to source/ and names the Markdown the reader rendered.
	Path string `json:"path"`
	// HTML is relative to html/ and names the fragment the reader produced.
	HTML  string `json:"html"`
	Title string `json:"title,omitempty"`
	Level int    `json:"level"`
	Order int    `json:"order"`
}

// Asset is one referenced resource.
type Asset struct {
	// Path is relative to assets/.
	Path string `json:"path"`
	// Type is the declared media type, informational: the served type is
	// decided by the entry's own extension, not by what the manifest claims.
	Type string `json:"type,omitempty"`
}

// Metadata is what a catalog row takes from a bundle.
type Metadata struct {
	Title       string
	Author      string
	CoverPath   string
	Fingerprint string
	Chapters    int
	Renderer    string
}

// Result is a bundle that passed validation.
type Result struct {
	Metadata Metadata
	// Manifest is returned as parsed, so a caller that needs the chapter
	// tree (the read-only web page, later) does not parse the archive twice.
	Manifest Manifest
}
