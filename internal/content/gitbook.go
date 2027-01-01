package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// ErrBundleNotInCalibre refuses a Markdown bundle for a Calibre folder.
//
// A Calibre book is a directory, a metadata.db row and an OPF, and this
// server's bundle support is built for a plain folder's one-file-one-book
// rule. Writing the file anyway would leave an archive Calibre does not
// list, which is invisible to every reader and impossible to explain.
var ErrBundleNotInCalibre = errors.New(
	"content: a Markdown bundle cannot be placed in a Calibre folder")

// ErrPDFNotInCalibre refuses a PDF for a Calibre folder until the Calibre
// writer records PDF formats. A wrong format row would make the book look
// like an EPUB.
var ErrPDFNotInCalibre = errors.New(
	"content: a PDF cannot be placed in a Calibre folder")

// refuseUnsupportedInCalibre answers before a folder is chosen whether this
// may go in at all.
//
// It has to live above the dispatch: a Calibre folder is written by
// placeCalibre, which never reaches Place, so a check inside Place alone let a
// bundle/PDF into a Calibre library with the wrong format record. A refusal
// has to be the answer to the folder, not to the path one folder happens to
// take.
func refuseUnsupportedInCalibre(folder store.Folder, up Upload) error {
	if folder.Kind != store.FolderCalibre {
		return nil
	}
	switch up.Kind {
	case KindBundle:
		return ErrBundleNotInCalibre
	case KindPDF:
		return ErrPDFNotInCalibre
	}
	return nil
}

// PublicationKind is what an upload turned out to be. It is decided by the
// validator that accepted the bytes, never by the name they arrived under: a
// reader that exports a bundle called "book.epub" should get a file the
// scanner will look at, and the server knows what it has.
type PublicationKind string

const (
	// KindEPUB is the zero value, so every caller that predates bundles
	// keeps saying what it always meant.
	KindEPUB   PublicationKind = ""
	KindBundle PublicationKind = "gitbook"
	KindPDF    PublicationKind = "pdf"
)

// bundleExtension is the extension a Markdown book bundle carries.
//
// It is ".zip" and not something more specific because a bundle is a ZIP —
// renaming the format would not make it more identifiable, and a reader that
// exports one has no reason to invent a suffix. What makes an archive a book
// is its manifest, and that is checked, not guessed from a name.
const bundleExtension = ".zip"

// isBundleName reports whether a file name could be a bundle. It decides
// nothing on its own: an archive that fails gitbook.Validate is skipped by
// the pass, so a plain ZIP in a watched folder is simply not a book.
func isBundleName(name string) bool {
	return strings.EqualFold(path.Ext(name), bundleExtension)
}

func isPDFName(name string) bool {
	return strings.EqualFold(path.Ext(name), pdfExtension)
}

// bundleLimits returns the limits this reconciler validates bundles with.
//
// A zero Reconciler — which is what every caller that predates bundles
// builds — gets the package defaults rather than a set of zeros that would
// refuse everything.
func (r *Reconciler) bundleLimits() gitbook.Limits {
	if r.bundles.Validate() == nil {
		return r.bundles
	}
	return gitbook.DefaultLimits()
}

// BundleLimits publishes the limits a pass validates bundles with.
//
// The upload route has to decide whether a bundle is readable before a folder
// is chosen, and the pass decides again afterwards. Two limit sets would let
// a file be accepted on upload and refused by the scan that catalogues it, so
// the route asks this rather than reaching for the package defaults.
func (r *Reconciler) BundleLimits() gitbook.Limits { return r.bundleLimits() }

// observeBundle reads one Markdown bundle into a catalog observation.
//
// It is the bundle's counterpart to readBook, and the difference between
// them is the whole point of the format: readBook asks the EPUB parser what
// the publication says, while this one believes the manifest, because the
// reader that exported the bundle already answered those questions from the
// same files this server would have to parse. Two answers to "what is this
// book called" is how a shelf ends up with two names for one book.
//
// No KOReader fingerprint is computed. That value exists so a KOReader
// client can name a book it holds by the first twelve kilobytes of its
// bytes, and a bundle is never opened by KOReader — but worse, two bundles
// share a ZIP header, so a fingerprint taken here could name two different
// books alike and fold their reading histories together.
func (r *Reconciler) observeBundle(
	ctx context.Context, rootPath string, file ScannedFile,
) (store.ObservedBook, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return store.ObservedBook{}, fmt.Errorf("%w: %s: %v",
			ErrRootMissing, rootPath, err)
	}
	defer root.Close()

	opened, err := root.OpenFile(
		file.RelativePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return store.ObservedBook{}, err
	}
	defer opened.Close()

	info, err := opened.Stat()
	if err != nil {
		return store.ObservedBook{}, err
	}
	if !info.Mode().IsRegular() {
		return store.ObservedBook{}, ErrUnsafePath
	}

	digest := sha256.New()
	if _, err := io.Copy(digest, opened); err != nil {
		return store.ObservedBook{}, err
	}
	// ReaderAt, so the copy above leaving the offset at EOF does not matter:
	// zip.NewReader seeks for itself.
	result, err := gitbook.Validate(ctx, opened, info.Size(), r.bundleLimits())
	if err != nil {
		return store.ObservedBook{}, err
	}

	obs := store.ObservedBook{
		RelativePath:     file.RelativePath,
		SizeBytes:        info.Size(),
		MTime:            info.ModTime().UTC(),
		ContentSHA256:    hex.EncodeToString(digest.Sum(nil)),
		OriginalFilename: path.Base(file.RelativePath),
		MediaType:        gitbook.MediaType,
		Title:            result.Metadata.Title,
	}
	if author := result.Metadata.Author; author != "" {
		obs.Contributors = append(obs.Contributors, store.ObservedContributor{
			Name: author,
			Role: store.ContributorRoleAuthor,
		})
	}
	return obs, nil
}

// logger is r.log with the package default behind it. A zero Reconciler is
// usable here — bundleLimits already falls back the same way — and a nil
// logger is otherwise a panic rather than a log line.
func (r *Reconciler) logger() *slog.Logger {
	if r.log == nil {
		return slog.Default()
	}
	return r.log
}

// readObservedBook reads one scanned file and says whether it was a book at
// all.
//
// The second result is what separates "this folder holds a file I could not
// read" from "this folder holds an archive that is not a book". The first
// makes a pass incomplete — it saw something it could not account for, so it
// may not conclude anything is gone. The second is a complete observation of
// a file that is simply not a publication, like the notes.txt beside it, and
// treating it as a failure would keep a folder permanently unable to mark a
// removed book missing.
func (r *Reconciler) readObservedBook(
	ctx context.Context, rootPath string, file ScannedFile, inSeries bool,
) (store.ObservedBook, bool, error) {
	if isBundleName(file.RelativePath) {
		return r.readNamedBundle(ctx, rootPath, file, inSeries)
	}
	if isPDFName(file.RelativePath) {
		return r.readNamedPDF(ctx, rootPath, file, inSeries)
	}
	// EPUB first, bundle second, and the order is not free either way: both
	// formats are ZIPs and both validators walk every entry, so whichever
	// runs first reads the whole file. It is a count argument — EPUBs are the
	// shelf and bundles are the exception — so the exception pays for the
	// second look and the shelf does not.
	obs, parsed, err := r.readBook(ctx, rootPath, file, inSeries)
	if err != nil || parsed {
		return obs, true, err
	}
	// The EPUB parser refused it. Usually that is the whole story: the file
	// is not a publication, and obs already catalogues it from its name. Not
	// always, though — a reader that exports a bundle as "book.epub" wrote a
	// perfectly good book, and only the name disagrees with the bytes. What
	// the file is decides, so the archive gets the last word.
	bundled, isBundle, err := r.bundleAfterEPUBRefusal(ctx, rootPath, file, inSeries)
	if err != nil {
		return store.ObservedBook{}, false, err
	}
	if isBundle {
		return bundled, true, nil
	}
	pdfObs, isPDF, err := r.pdfAfterEPUBRefusal(ctx, rootPath, file, inSeries)
	if err != nil {
		return store.ObservedBook{}, false, err
	}
	if isPDF {
		return pdfObs, true, nil
	}
	return obs, true, nil
}

// readNamedBundle is the branch for a file whose name claims a bundle.
//
// An archive that fails validation is skipped rather than catalogued: a plain
// ZIP in a watched folder is somebody's backup, and turning it into a book
// named after the file would fill a shelf with things nothing can open.
func (r *Reconciler) readNamedBundle(
	ctx context.Context, rootPath string, file ScannedFile, inSeries bool,
) (store.ObservedBook, bool, error) {
	obs, err := r.observeBundle(ctx, rootPath, file)
	if err != nil {
		if _, isContent := gitbook.ErrorCode(err); isContent {
			r.logger().Info("skipping an archive that is not a book bundle",
				"path", file.RelativePath, "error", err)
			return store.ObservedBook{}, false, nil
		}
		// A cancelled request, a broken root or a filesystem error is not a
		// verdict on the file, and the caller still needs to know.
		return store.ObservedBook{}, false, err
	}
	applyFilename(&obs, file.RelativePath, inSeries)
	return obs, true, nil
}

// bundleAfterEPUBRefusal asks the archive whether a file the EPUB parser
// refused is a bundle under a name that lied.
//
// This is the half of the dispatch a name cannot do. Without it a bundle
// renamed to ".epub" was catalogued from its name as an EPUB, marked active,
// given a Read button, and handed to a reader that answered 415 — and the
// upload route refused the same bytes with a 422, so the file could not even
// be re-sent under a name the server would accept.
func (r *Reconciler) bundleAfterEPUBRefusal(
	ctx context.Context, rootPath string, file ScannedFile, inSeries bool,
) (store.ObservedBook, bool, error) {
	archive, err := looksLikeArchiveAt(rootPath, file.RelativePath)
	if err != nil {
		return store.ObservedBook{}, false, err
	}
	if !archive {
		return store.ObservedBook{}, false, nil
	}
	obs, err := r.observeBundle(ctx, rootPath, file)
	if err != nil {
		if _, isContent := gitbook.ErrorCode(err); isContent {
			// A ZIP that is not a bundle either. The EPUB parser's refusal
			// stands and the file keeps the name-derived catalog row.
			return store.ObservedBook{}, false, nil
		}
		return store.ObservedBook{}, false, err
	}
	applyFilename(&obs, file.RelativePath, inSeries)
	// The catalog records what the file is, not what the request called it: a
	// bundle served as "book.epub" would be handed to an EPUB reader that
	// cannot open it. The relative path is untouched — that is where the file
	// actually lives.
	obs.OriginalFilename = bundleFilename(file.RelativePath)
	r.logger().Info("cataloguing a Markdown bundle named as a book",
		"path", file.RelativePath)
	return obs, true, nil
}

// looksLikeArchiveAt answers the cheap half of the bundle question for a file
// under a folder root: do these bytes start like a ZIP?
//
// It opens the file for four bytes rather than handing it to the validator,
// because the answer "no" is the common one and it costs nothing to get. The
// root is opened read-only and the open refuses symlinks, the same way every
// other read in this package does.
func looksLikeArchiveAt(rootPath, relativePath string) (bool, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return false, fmt.Errorf("%w: %s: %v", ErrRootMissing, rootPath, err)
	}
	defer root.Close()

	opened, err := root.OpenFile(
		relativePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false, err
	}
	defer opened.Close()

	info, err := opened.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, ErrUnsafePath
	}
	return gitbook.LooksLikeArchive(opened, info.Size()), nil
}

// fingerprintIfMissingFor is fingerprintIfMissing with the bundle exclusion
// in one place.
//
// The KOReader fingerprint is a 12-byte prefix of MD5 over the first
// kilobytes of a file, which two ZIP archives can share; giving one to a
// bundle would let workident fold two books into one work. Bundles are
// therefore never fingerprinted, and the pass records nothing for them
// rather than opening a file to compute a value it will not store.
func (r *Reconciler) fingerprintIfMissingFor(
	rootPath string, prior store.KnownBook, file ScannedFile,
) string {
	if prior.MediaType == gitbook.MediaType || isBundleName(file.RelativePath) {
		return ""
	}
	// An older row may lack the bundle media type even when the file is
	// a bundle under an EPUB name. Validate those bytes before backfilling:
	// a ZIP header alone would also exclude EPUBs from fingerprinting.
	if prior.PartialMD5 == "" && r.isBundleAt(rootPath, file.RelativePath) {
		return ""
	}
	return r.fingerprintIfMissing(rootPath, prior, file)
}

// isBundleAt reports whether a file's bytes are a Markdown bundle. It asks
// the validator rather than a ZIP header: an EPUB is a ZIP too.
func (r *Reconciler) isBundleAt(rootPath, relativePath string) bool {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return false
	}
	defer root.Close()
	opened, err := root.OpenFile(relativePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	_, err = gitbook.Validate(context.Background(), opened, info.Size(), r.bundleLimits())
	return err == nil
}

// bundleFilename is the name a bundle is catalogued under when the pass found
// it under a name that lied.
//
// Only the extension moves: the file is still at its relative path, and this
// is the name a client is offered when it saves or opens the book.
func bundleFilename(relative string) string {
	base := path.Base(relative)
	ext := path.Ext(base)
	if strings.EqualFold(ext, bundleExtension) {
		return base
	}
	return strings.TrimSuffix(base, ext) + bundleExtension
}

// bundleSuffix is the extension Place gives an upload.
//
// A bundle keeps the .zip its reader exported: the scanner looks for that
// extension, and a bundle renamed to .epub would be handed to the EPUB
// validator, fail, and — because a failed EPUB is catalogued from its name
// — become a book nothing can open. A PDF keeps its own extension for the
// same reason.
func bundleSuffix(up Upload) string {
	switch up.Kind {
	case KindBundle:
		return bundleExtension
	case KindPDF:
		return pdfExtension
	default:
		return publicationExtension
	}
}

// bookStem is the name Place builds candidates from.
//
// The extension a scan looks for is added back by bundleSuffix, never carried
// in from the request, so whatever the request called the file has to come off
// first — or "Harness.zip" is written as "Harness.zip.zip" and "Harness.ZIP"
// as "Harness.ZIP.zip". Every known publication/archive extension is stripped
// case-insensitively because the dispatch accepts ".ZIP", ".PDF" and ".EPUB"
// as names while the bytes decide what the file really is.
func bookStem(up Upload) string {
	stem := SanitizeBookFilename(up.Base)
	// Any known publication/archive extension comes off, not just the kind's
	// own: the name a file arrived under is a hint the dispatch has already
	// stopped believing, and a bundle exported as "Book.EPUB" must not be
	// written as "Book.EPUB.zip".
	if ext := path.Ext(stem); isKnownUploadExtension(ext) {
		stem = stem[:len(stem)-len(ext)]
	}
	if stem == "" {
		stem = "book"
	}
	return stem
}

func isKnownUploadExtension(ext string) bool {
	switch strings.ToLower(ext) {
	case publicationExtension, pdfExtension, bundleExtension:
		return true
	default:
		return false
	}
}

// candidateName is the Nth name Place may use for a book.
func candidateName(stem, suffix string, attempt int) string {
	if attempt == 0 {
		return stem + suffix
	}
	return stem + " (" + fmt.Sprint(attempt+1) + ")" + suffix
}

// placeName is the name family a book may occupy: every numbered variant
// Place could have produced for this stem and suffix.
func placeName(stem, suffix string, attempts int) []string {
	names := make([]string, 0, attempts)
	for attempt := 0; attempt < attempts; attempt++ {
		names = append(names, candidateName(stem, suffix, attempt))
	}
	return names
}

// reusePlacedFile finds a file this upload already wrote and returns it
// instead of writing a second copy.
//
// The catalog's digest lookup cannot answer this: it only knows books a pass
// has catalogued, and the whole point of the 202 answer is that the bytes
// are on disk before that happens. So a retry after a lost response would
// create "Book (2).zip" beside "Book.zip", and the folder would end up with
// two rows for one upload — the exact duplicate the digest check exists to
// prevent, arriving through the door it does not watch.
//
// Only a same-sized regular file is read, and only its digest is compared;
// a byte count is free and a digest is not, so the cheap test comes first.
// Every open is rooted and refuses symlinks, because a watched folder is
// somebody's directory and these names come from a request.
func reusePlacedFile(
	ctx context.Context, root *os.Root, stem, suffix string, up Upload,
) (string, bool) {
	if up.SHA256 == "" || up.Size <= 0 {
		return "", false
	}
	for _, name := range placeName(stem, suffix, maxNameAttempts) {
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() != up.Size {
			continue
		}
		file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			continue
		}
		digest := sha256.New()
		_, copyErr := io.Copy(digest, io.LimitReader(contextReader(ctx, file), up.Size+1))
		file.Close()
		if copyErr != nil {
			if ctx.Err() != nil {
				return "", false
			}
			continue
		}
		if hex.EncodeToString(digest.Sum(nil)) == up.SHA256 {
			return name, true
		}
	}
	return "", false
}

// contextReader stops a long read once the request is gone. The content
// package has no other use for it; it lives here beside the one caller
// rather than in a shared file.
func contextReader(ctx context.Context, src io.Reader) io.Reader {
	return &cancelReader{ctx: ctx, src: src}
}

type cancelReader struct {
	ctx context.Context
	src io.Reader
}

func (r *cancelReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(buffer)
}
