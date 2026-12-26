//go:build unix

package content

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chmouel/liseur-sync/internal/epub"
	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// storeFolder is a plain folder that accepts uploads, which is the only kind
// a bundle may go into.
func storeFolder(t *testing.T, root string) store.Folder {
	t.Helper()
	return store.Folder{
		ID: store.NewID(), Name: "Books", RootPath: root,
		Kind: store.FolderPlain, AcceptsUploads: true,
	}
}

func bundleDigest(t *testing.T, body []byte) string {
	t.Helper()
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// These tests are unix rather than linux so they run where the developer
// does. The rest of this package's tests are linux-only, which is why the
// Markdown work needed its own file to be exercised at all outside CI.

func bundleBytes(t *testing.T, title, author string) []byte {
	t.Helper()
	manifest := gitbook.Manifest{
		Format:   gitbook.Format,
		Version:  gitbook.FormatVersion,
		Title:    title,
		Author:   author,
		Chapters: []gitbook.Chapter{{Path: "intro.md", HTML: "intro.md.html"}},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal: %v", err)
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

func TestBookStemKeepsOneExtension(t *testing.T) {
	cases := []struct {
		name string
		up   Upload
		want string
	}{
		{
			// A scan looks for .zip, and the suffix is added by
			// bundleSuffix; carrying the request's extension in as well
			// produced "Harness.zip.zip".
			name: "bundle from a zip name",
			up:   Upload{Base: "Harness Engineering.zip", Kind: KindBundle},
			want: "Harness Engineering",
		},
		{
			// isBundleName accepts ".ZIP" as a bundle name, so a case-blind
			// strip is what keeps "Harness.ZIP.zip" off the disk.
			name: "bundle from a shouted zip name",
			up:   Upload{Base: "Harness Engineering.ZIP", Kind: KindBundle},
			want: "Harness Engineering",
		},
		{
			// The bundle branch must also honour a name that claims to be an
			// EPUB: the dispatch believes the bytes, not the suffix.
			name: "bundle from an epub name",
			up:   Upload{Base: "Harness Engineering.EPUB", Kind: KindBundle},
			want: "Harness Engineering",
		},
		{
			name: "bundle from a bare name",
			up:   Upload{Base: "Harness Engineering", Kind: KindBundle},
			want: "Harness Engineering",
		},
		{
			// SanitizeBookFilename trims a lowercase ".epub" only, so the
			// stem rule strips the kind's own extension itself rather than
			// trusting it.
			name: "epub from a shouted name",
			up:   Upload{Base: "Ann Leckie - Ancillary Justice.EPUB", Kind: KindEPUB},
			want: "Ann Leckie - Ancillary Justice",
		},
		{
			name: "epub keeps its old behaviour",
			up:   Upload{Base: "Ann Leckie - Ancillary Justice.epub", Kind: KindEPUB},
			want: "Ann Leckie - Ancillary Justice",
		},
		{
			name: "a dotted title is not an extension",
			up:   Upload{Base: "My Book v1.2.epub", Kind: KindEPUB},
			want: "My Book v1.2",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := bookStem(testCase.up); got != testCase.want {
				t.Fatalf("bookStem(%q) = %q, want %q",
					testCase.up.Base, got, testCase.want)
			}
		})
	}
}

func TestBundleSuffixFollowsTheKind(t *testing.T) {
	if got := bundleSuffix(Upload{Kind: KindBundle}); got != ".zip" {
		t.Fatalf("bundle suffix = %q", got)
	}
	if got := bundleSuffix(Upload{}); got != ".epub" {
		t.Fatalf("epub suffix = %q", got)
	}
}

// TestPlaceReusesTheFileItAlreadyWrote is the retry path: the same bytes,
// offered twice, leave one file.
func TestPlaceReusesTheFileItAlreadyWrote(t *testing.T) {
	root := t.TempDir()
	folder := storeFolder(t, root)
	body := bundleBytes(t, "Harness Engineering", "Ada Lovelace")

	first, err := Place(t.Context(), folder, Upload{
		Source: bytes.NewReader(body),
		Size:   int64(len(body)),
		Base:   "Harness Engineering.zip",
		Kind:   KindBundle,
	})
	if err != nil {
		t.Fatalf("first Place: %v", err)
	}
	if first != "Harness Engineering.zip" {
		t.Fatalf("placed as %q", first)
	}
	second, err := Place(t.Context(), folder, Upload{
		Source: bytes.NewReader(body),
		Size:   int64(len(body)),
		Base:   "Harness Engineering.zip",
		Kind:   KindBundle,
		SHA256: bundleDigest(t, body),
	})
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if second != first {
		t.Fatalf("the retry wrote %q beside %q", second, first)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the folder holds %d files, want 1", len(entries))
	}
}

// TestPlaceFindsTheNumberedCopyWhenTheNameIsFree covers the ordering that a
// same-name check alone gets wrong: the first attempt landed on "Book (2).zip"
// because "Book.zip" was taken, and by the retry "Book.zip" has been removed.
func TestPlaceFindsTheNumberedCopyWhenTheNameIsFree(t *testing.T) {
	root := t.TempDir()
	folder := storeFolder(t, root)
	body := bundleBytes(t, "Harness Engineering", "Ada Lovelace")
	if err := os.WriteFile(filepath.Join(root, "Harness Engineering (2).zip"),
		body, 0o644); err != nil {
		t.Fatal(err)
	}

	relative, err := Place(t.Context(), folder, Upload{
		Source: bytes.NewReader(body),
		Size:   int64(len(body)),
		Base:   "Harness Engineering.zip",
		Kind:   KindBundle,
		SHA256: bundleDigest(t, body),
	})
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	if relative != "Harness Engineering (2).zip" {
		t.Fatalf("placed as %q, want the copy already on disk", relative)
	}
}

// TestPlaceWritesASecondCopyWhenTheBytesDiffer is the other half of the
// rule: a different book that happens to share a title is a new file.
func TestPlaceWritesASecondCopyWhenTheBytesDiffer(t *testing.T) {
	root := t.TempDir()
	folder := storeFolder(t, root)
	first := bundleBytes(t, "Harness Engineering", "Ada Lovelace")
	second := bundleBytes(t, "Harness Engineering", "Grace Hopper")

	if _, err := Place(t.Context(), folder, Upload{
		Source: bytes.NewReader(first), Size: int64(len(first)),
		Base: "Harness Engineering.zip", Kind: KindBundle,
		SHA256: bundleDigest(t, first),
	}); err != nil {
		t.Fatalf("first: %v", err)
	}
	relative, err := Place(t.Context(), folder, Upload{
		Source: bytes.NewReader(second), Size: int64(len(second)),
		Base: "Harness Engineering.zip", Kind: KindBundle,
		SHA256: bundleDigest(t, second),
	})
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if relative != "Harness Engineering (2).zip" {
		t.Fatalf("placed as %q", relative)
	}
}

// TestObserveBundleBelievesTheManifest is what the catalog gets: the title
// and author from the export, and no KOReader fingerprint, because two ZIP
// headers could name two books alike.
func TestObserveBundleBelievesTheManifest(t *testing.T) {
	root := t.TempDir()
	body := bundleBytes(t, "Harness Engineering", "Ada Lovelace")
	if err := os.WriteFile(filepath.Join(root, "harness.zip"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	reconciler := &Reconciler{}
	obs, err := reconciler.observeBundle(t.Context(), root, ScannedFile{
		RelativePath: "harness.zip",
		SizeBytes:    int64(len(body)),
	})
	if err != nil {
		t.Fatalf("observeBundle: %v", err)
	}
	if obs.Title != "Harness Engineering" {
		t.Errorf("title = %q", obs.Title)
	}
	if len(obs.Contributors) != 1 || obs.Contributors[0].Name != "Ada Lovelace" {
		t.Errorf("contributors = %+v", obs.Contributors)
	}
	if obs.MediaType != gitbook.MediaType {
		t.Errorf("media type = %q", obs.MediaType)
	}
	if obs.PartialMD5 != "" {
		t.Errorf("a bundle was fingerprinted: %q", obs.PartialMD5)
	}
	if obs.ContentSHA256 == "" {
		t.Error("no digest")
	}
}

// TestObserveBundleReportsAnArchiveThatIsNotABook states the distinction the
// pass relies on: ErrNotABundle is a content verdict, not a read failure.
func TestObserveBundleRejectsAPlainArchive(t *testing.T) {
	root := t.TempDir()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, _ := writer.Create("notes.txt")
	_, _ = file.Write([]byte("hello"))
	_ = writer.Close()
	if err := os.WriteFile(filepath.Join(root, "notes.zip"), buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	reconciler := &Reconciler{}
	_, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "notes.zip",
		SizeBytes:    int64(buffer.Len()),
	}, false)
	if err != nil {
		t.Fatalf("a plain archive is not an error: %v", err)
	}
	if isBook {
		t.Fatal("a plain archive was reported as a book")
	}
}

// TestReadObservedBookFindsABundleUnderAnEPUBName is the P1 dispatch, on the
// side the pass runs: a reader that exports a bundle as "Book.epub" wrote a
// book, and the parser's refusal of the name was never a statement about the
// file. Before this the file became an EPUB row nothing could open.
func TestReadObservedBookFindsABundleUnderAnEPUBName(t *testing.T) {
	root := t.TempDir()
	body := bundleBytes(t, "Harness Engineering", "Ada Lovelace")
	if err := os.WriteFile(filepath.Join(root, "Harness Engineering.epub"),
		body, 0o644); err != nil {
		t.Fatal(err)
	}

	reconciler := &Reconciler{epub: epub.DefaultLimits()}
	obs, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "Harness Engineering.epub",
		SizeBytes:    int64(len(body)),
	}, false)
	if err != nil {
		t.Fatalf("readObservedBook: %v", err)
	}
	if !isBook {
		t.Fatal("a bundle under an .epub name was not reported as a book")
	}
	if obs.MediaType != gitbook.MediaType {
		t.Errorf("media type = %q, want %q", obs.MediaType, gitbook.MediaType)
	}
	if obs.Title != "Harness Engineering" {
		t.Errorf("title = %q, want the manifest's", obs.Title)
	}
	// The relative path is where the file actually is; the name a client is
	// offered is the archive it really has.
	if obs.RelativePath != "Harness Engineering.epub" {
		t.Errorf("relative path = %q", obs.RelativePath)
	}
	if obs.OriginalFilename != "Harness Engineering.zip" {
		t.Errorf("original filename = %q, want a .zip", obs.OriginalFilename)
	}
	if obs.PartialMD5 != "" {
		t.Errorf("a bundle was fingerprinted: %q", obs.PartialMD5)
	}
}

// TestReadObservedBookStillCatalogsABrokenEPUBFromItsName is the regression
// the bundle fallback could have caused: a file that fails both validators is
// still what it always was — a publication catalogued from its name, visible
// in the shelf, owned by whoever put it there.
func TestReadObservedBookStillCatalogsABrokenEPUBFromItsName(t *testing.T) {
	root := t.TempDir()
	body := []byte("this is not a zip and not an epub")
	if err := os.WriteFile(filepath.Join(root, "Ann Leckie - Ancillary Justice.epub"),
		body, 0o644); err != nil {
		t.Fatal(err)
	}

	reconciler := &Reconciler{epub: epub.DefaultLimits()}
	obs, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "Ann Leckie - Ancillary Justice.epub",
		SizeBytes:    int64(len(body)),
	}, false)
	if err != nil {
		t.Fatalf("readObservedBook: %v", err)
	}
	if !isBook {
		t.Fatal("an unreadable EPUB is still catalogued")
	}
	if obs.MediaType != "application/epub+zip" {
		t.Errorf("media type = %q", obs.MediaType)
	}
	if obs.Title != "Ann Leckie - Ancillary Justice" {
		t.Errorf("title = %q, want the one the name carries", obs.Title)
	}
	if obs.PartialMD5 == "" {
		t.Error("an EPUB should still be fingerprinted")
	}
	if obs.OriginalFilename != "Ann Leckie - Ancillary Justice.epub" {
		t.Errorf("original filename = %q", obs.OriginalFilename)
	}
}

// TestReadObservedBookLeavesAPlainArchiveAloneUnderAnEPUBName is the other
// half of the second look: a ZIP that is not a bundle gets no bundle row, and
// keeps the name-derived one the EPUB parser's refusal already built.
func TestReadObservedBookLeavesAPlainArchiveAloneUnderAnEPUBName(t *testing.T) {
	root := t.TempDir()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, _ := writer.Create("notes.txt")
	_, _ = file.Write([]byte("nothing to see"))
	_ = writer.Close()
	if err := os.WriteFile(filepath.Join(root, "Journal.epub"), buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	reconciler := &Reconciler{epub: epub.DefaultLimits()}
	obs, isBook, err := reconciler.readObservedBook(t.Context(), root, ScannedFile{
		RelativePath: "Journal.epub",
		SizeBytes:    int64(buffer.Len()),
	}, false)
	if err != nil {
		t.Fatalf("readObservedBook: %v", err)
	}
	if !isBook {
		t.Fatal("a ZIP under an .epub name is still catalogued from its name")
	}
	if obs.MediaType != "application/epub+zip" {
		t.Fatalf("media type = %q, want the EPUB fallback", obs.MediaType)
	}
	if obs.Title != "Journal" {
		t.Fatalf("title = %q", obs.Title)
	}
}

// TestIngestRefusesABundleInACalibreFolder covers the branch that used to slip
// through: a Calibre folder writes through placeCalibre, which never calls
// Place, so the refusal kept inside Place only ever answered for plain
// folders. A bundle that got past it became a metadata.db row whose file no
// reader can open.
func TestIngestRefusesABundleInACalibreFolder(t *testing.T) {
	ingester := &Ingester{}
	_, err := ingester.Ingest(t.Context(),
		store.Folder{Kind: store.FolderCalibre, AcceptsUploads: true},
		Upload{Kind: KindBundle})
	if !errors.Is(err, ErrBundleNotInCalibre) {
		t.Fatalf("Ingest = %v, want ErrBundleNotInCalibre", err)
	}
}

// TestFingerprintBackfillDoesNotMistakeAnEPUBForABundle is the other side of
// the bundle exclusion: a ZIP header alone is not a bundle. Every EPUB is a
// ZIP, and a fingerprint backfill that stops at the magic bytes leaves an
// un-fingerprinted EPUB without the KOReader name it is owed.
func TestFingerprintBackfillDoesNotMistakeAnEPUBForABundle(t *testing.T) {
	root := t.TempDir()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, _ := writer.Create("mimetype")
	_, _ = file.Write([]byte("application/epub+zip"))
	_ = writer.Close()
	body := buffer.Bytes()
	if err := os.WriteFile(filepath.Join(root, "one.epub"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	reconciler := &Reconciler{}
	got := reconciler.fingerprintIfMissingFor(root,
		store.KnownBook{RelativePath: "one.epub"},
		ScannedFile{RelativePath: "one.epub", SizeBytes: int64(len(body))})
	if got == "" {
		t.Fatal("an un-fingerprinted EPUB was mistaken for a bundle and got no fingerprint")
	}

	bundle := bundleBytes(t, "Harness Engineering", "Ada Lovelace")
	if err := os.WriteFile(filepath.Join(root, "harness.zip"), bundle, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := reconciler.fingerprintIfMissingFor(root,
		store.KnownBook{RelativePath: "harness.zip"},
		ScannedFile{RelativePath: "harness.zip", SizeBytes: int64(len(bundle))}); got != "" {
		t.Fatalf("a bundle got a fingerprint: %q", got)
	}
}

func TestFingerprintBackfillSkipsCataloguedBundleUnderEPUBName(t *testing.T) {
	root := t.TempDir()
	const name = "harness.epub"
	bundle := bundleBytes(t, "Harness Engineering", "Ada Lovelace")
	if err := os.WriteFile(filepath.Join(root, name), bundle, 0o644); err != nil {
		t.Fatal(err)
	}
	file := ScannedFile{RelativePath: name, SizeBytes: int64(len(bundle))}

	// An older catalog row without the bundle media type still needs
	// the byte-based fallback to avoid assigning a KOReader fingerprint.
	r := NewReconciler(nil, ScanLimits{}, epub.DefaultLimits(), nil)
	prior := store.KnownBook{MediaType: "application/epub+zip"}
	if got := r.fingerprintIfMissingFor(root, prior, file); got != "" {
		t.Fatalf("a legacy bundle got a fingerprint: %q", got)
	}

	// The current validator would reject this bundle under tighter limits
	// and fall through to fingerprinting if the pass tried it again.
	r.bundles = gitbook.DefaultLimits()
	r.bundles.MaxEntries = 1
	prior.MediaType = gitbook.MediaType
	if got := r.fingerprintIfMissingFor(root, prior, file); got != "" {
		t.Fatalf("a catalogued bundle fell through to fingerprinting: %q", got)
	}
}
