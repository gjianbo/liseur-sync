//go:build unix

package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/chmouel/liseur-sync/internal/content"
	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// makeBundle writes a bundle the way a reader's export would: a manifest, a
// GitBook source tree and the rendered chapters. It is deliberately minimal —
// what these tests are about is the route, not the format.
func makeBundle(t *testing.T, title, author string) []byte {
	t.Helper()
	manifest := gitbook.Manifest{
		Format:            gitbook.Format,
		Version:           gitbook.FormatVersion,
		Renderer:          "test",
		SourceFingerprint: "0123456789abcdef",
		Title:             title,
		Author:            author,
		Chapters: []gitbook.Chapter{
			{Path: "intro.md", HTML: "intro.md.html", Title: "Intro", Level: 0, Order: 0},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range []struct{ name, content string }{
		{gitbook.ManifestEntry, string(raw)},
		{"source/SUMMARY.md", "- [Intro](intro.md)\n"},
		{"source/intro.md", "# Intro\n"},
		{"html/intro.md.html", "<h1>Intro</h1>"},
	} {
		file, err := writer.Create(entry.name)
		if err != nil {
			t.Fatalf("create %s: %v", entry.name, err)
		}
		if _, err := file.Write([]byte(entry.content)); err != nil {
			t.Fatalf("write %s: %v", entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return buffer.Bytes()
}

func TestUploadCataloguesABundle(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)

	resp, got := f.upload(t, token, "harness.zip", makeBundle(t, "Harness Engineering", "Ada Lovelace"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%v)", resp.StatusCode, got)
	}
	relative, _ := got["relative_path"].(string)
	if filepath.Ext(relative) != ".zip" {
		t.Fatalf("relative_path = %q, want a .zip", relative)
	}
	if _, err := os.Stat(filepath.Join(f.root, relative)); err != nil {
		t.Fatalf("the bundle is not on the disk: %v", err)
	}

	book, err := f.st.CatalogBookByID(t.Context(), "", got["book_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if book.MediaType != gitbook.MediaType {
		t.Fatalf("media type = %q, want %q", book.MediaType, gitbook.MediaType)
	}
	// The title comes from the manifest, not from the file name: the reader
	// that exported the bundle already answered that question.
	if book.Title != "Harness Engineering" {
		t.Fatalf("title = %q", book.Title)
	}
}

// TestUploadCataloguesABundleNamedAsAnEPUB is the upload half of the P1
// dispatch: the bytes are a bundle, the name says EPUB, and the route must
// answer with the file it actually received. Refusing with "not a readable
// EPUB" was true about the name and false about the book, and it left the
// reader no way to send the same export again.
func TestUploadCataloguesABundleNamedAsAnEPUB(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)

	resp, got := f.upload(t, token, "harness.epub",
		makeBundle(t, "Harness Engineering", "Ada Lovelace"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%v)", resp.StatusCode, got)
	}
	relative, _ := got["relative_path"].(string)
	if filepath.Ext(relative) != ".zip" {
		t.Fatalf("relative_path = %q, want the archive it really is", relative)
	}
	if _, err := os.Stat(filepath.Join(f.root, relative)); err != nil {
		t.Fatalf("the bundle is not on the disk: %v", err)
	}
	book, err := f.st.CatalogBookByID(t.Context(), "", got["book_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if book.MediaType != gitbook.MediaType {
		t.Fatalf("media type = %q, want %q", book.MediaType, gitbook.MediaType)
	}
	if book.Title != "Harness Engineering" {
		t.Fatalf("title = %q", book.Title)
	}
}

// TestUploadRefusesAGarbageFileCalledAnEPUB keeps the fallback honest: a file
// that is neither a bundle nor an EPUB is still a 422 about the book, not a
// second chance that swallows the error.
func TestUploadRefusesAGarbageFileCalledAnEPUB(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)

	resp, got := f.upload(t, token, "harness.epub", []byte("not an epub at all"))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (%v)", resp.StatusCode, got)
	}
	entries, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a refused upload left %d files behind", len(entries))
	}
}

// TestUploadRefusesABundleInACalibreFolderBeforeDoingAnyWork is P6: the
// refusal used to arrive from the write, after a digest lookup and after a
// cover had been fished out of an archive that has none. Nothing may be
// written, no book row may appear, and the spool must be gone.
func TestUploadRefusesABundleInACalibreFolder(t *testing.T) {
	f := newFolderFixture(t)
	library := store.Folder{
		ID: store.NewID(), Name: "Calibre", RootPath: newCalibreLibrary(t),
		Kind: store.FolderCalibre, AcceptsUploads: true,
	}
	if err := f.st.CreateFolder(t.Context(), library); err != nil {
		t.Fatal(err)
	}
	if err := f.st.AssignUserFolder(t.Context(), f.user.ID, library.ID); err != nil {
		t.Fatal(err)
	}
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)
	saved := f.folder
	f.folder = library
	resp, got := f.upload(t, token, "harness.zip",
		makeBundle(t, "Harness Engineering", "Ada Lovelace"))
	f.folder = saved
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (%v)", resp.StatusCode, got)
	}
	entries, err := os.ReadDir(library.RootPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "metadata.db" {
			t.Fatalf("a refused bundle left %q in the library", entry.Name())
		}
	}
	assertNoSpool(t, f.srv.Cfg.Content.CacheDir)
}

// TestUploadValidatesBundlesWithThePassLimits pins the one answer to "how big
// may a bundle be". The route asked the package defaults while the pass asked
// the reconciler, so a deployment that configured them would have accepted a
// file here and refused it a moment later in the scan.
func TestUploadValidatesBundlesWithThePassLimits(t *testing.T) {
	f := newFolderFixture(t)
	fromRoute := f.srv.Ingest.BundleLimits()
	fromPass := f.rec.BundleLimits()
	if fromRoute != fromPass {
		t.Fatalf("route limits %+v, pass limits %+v", fromRoute, fromPass)
	}
	if fromRoute != gitbook.DefaultLimits() {
		t.Fatalf("limits = %+v, want the package defaults", fromRoute)
	}
}

// TestUploadSaysWhatIsWrongWithAnArchive is the difference between a
// refusal a reader can act on and one that reads like a bug: an archive that
// is not a bundle is not a broken EPUB.
func TestUploadRefusesAnArchiveThatIsNotABundle(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, _ := writer.Create("notes.txt")
	_, _ = file.Write([]byte("nothing to see"))
	_ = writer.Close()

	resp, got := f.upload(t, token, "notes.zip", buffer.Bytes())
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (%v)", resp.StatusCode, got)
	}
	entries, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a refused upload left %d files behind", len(entries))
	}
}

// TestDownloadServesABundleAsOpaqueBytes pins the served type. A bundle is
// not application/zip, because a browser (and several clients) would try to
// unzip it; octet-stream is what makes a download a download.
func TestDownloadServesABundleAsOpaqueBytes(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)
	body := makeBundle(t, "Harness Engineering", "Ada Lovelace")
	_, got := f.upload(t, token, "harness.zip", body)
	bookID, _ := got["book_id"].(string)
	if bookID == "" {
		t.Fatalf("no book id in %v", got)
	}

	req, _ := http.NewRequest(http.MethodGet,
		f.ts.URL+"/v1/books/"+bookID+"/download", nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	downloaded, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(downloaded, body) {
		t.Fatal("the served bytes are not the uploaded bytes")
	}
}

// blindIngest places files without letting a pass catalogue them, which is
// the state a client sees as 202: the bytes are on the disk and no row
// describes them yet. It is the only way to reach the retry path from a
// route whose own pass normally succeeds.
type blindIngest struct {
	folder store.Folder
	placed []string
}

func (b *blindIngest) Ingest(
	ctx context.Context, folder store.Folder, up content.Upload,
) (string, error) {
	relative, err := content.Place(ctx, folder, up)
	if err == nil {
		b.placed = append(b.placed, relative)
	}
	return relative, err
}

// BundleLimits answers with the package defaults: this double never reaches
// the reconciler, and the limits it would have returned are the ones the route
// falls back to anyway.
func (b *blindIngest) BundleLimits() gitbook.Limits { return gitbook.DefaultLimits() }

func (b *blindIngest) IngestAudiobook(
	context.Context, store.Folder, store.CatalogBook, content.AudiobookUpload,
) (string, error) {
	return "", content.ErrUploadsRefused
}

// TestUploadReusesBytesItAlreadyWrote is the duplicate that the digest
// lookup cannot catch. When the first response was lost, the catalog holds
// no row for those bytes, so a retry that only asks the catalog would write
// "Harness (2).zip" beside the file the first attempt made — and the folder
// would hold one upload twice.
func TestUploadReusesBytesItAlreadyWrote(t *testing.T) {
	f := newFolderFixture(t)
	f.allowUploads(t)
	token := f.mintToken(t, f.user.ID, store.ScopeLibraryUpload)
	blind := &blindIngest{folder: f.folder}
	f.srv.Ingest = blind

	body := makeBundle(t, "Harness Engineering", "Ada Lovelace")

	resp, got := f.upload(t, token, "harness.zip", body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("first upload: status = %d, want 202 (%v)", resp.StatusCode, got)
	}
	resp, got = f.upload(t, token, "harness.zip", body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("retry: status = %d, want 202 (%v)", resp.StatusCode, got)
	}

	if len(blind.placed) != 2 {
		t.Fatalf("placed %d files, want two attempts", len(blind.placed))
	}
	if blind.placed[0] != blind.placed[1] {
		t.Fatalf("the retry wrote %q beside %q", blind.placed[1], blind.placed[0])
	}
	entries, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the folder holds %d files, want the one the first attempt wrote",
			len(entries))
	}
}

// TestWithoutBundlesOmitsThemFromOPDS states the feed rule directly: a
// KOReader that downloaded a bundle would hold a book it cannot open.
func TestWithoutBundlesOmitsThemFromOPDS(t *testing.T) {
	books := []store.CatalogBook{
		{ID: "epub", MediaType: "application/epub+zip"},
		{ID: "bundle", MediaType: gitbook.MediaType},
		{ID: "other", MediaType: "application/octet-stream"},
	}
	kept := withoutBundles(books)
	if len(kept) != 2 {
		t.Fatalf("kept %d books, want 2", len(kept))
	}
	for _, book := range kept {
		if book.ID == "bundle" {
			t.Fatal("a bundle reached the feed")
		}
	}
}
