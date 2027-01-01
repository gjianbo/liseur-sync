//go:build unix

package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"syscall"

	pdfmeta "github.com/chmouel/liseur-sync/internal/pdf"
	"github.com/chmouel/liseur-sync/internal/store"
	"github.com/chmouel/liseur-sync/internal/workident"
)

func (r *Reconciler) readNamedPDF(
	ctx context.Context, rootPath string, file ScannedFile, inSeries bool,
) (store.ObservedBook, bool, error) {
	obs, err := r.observePDF(ctx, rootPath, file, inSeries)
	if err != nil {
		if isUnusablePDF(err) {
			r.logger().Info("skipping a PDF that is not readable",
				"path", file.RelativePath, "error", err)
			return store.ObservedBook{}, false, nil
		}
		return store.ObservedBook{}, false, err
	}
	return obs, true, nil
}

// isUnusablePDF reports the content verdicts a pass treats as "not a book"
// rather than a read failure: a broken, encrypted or oversized PDF is a file
// the server cannot serve, and leaving the pass incomplete over it would stop
// the catalog from ever concluding that another book is gone.
func isUnusablePDF(err error) bool {
	return errors.Is(err, pdfmeta.ErrInvalid) ||
		errors.Is(err, pdfmeta.ErrEncrypted) ||
		errors.Is(err, pdfmeta.ErrTooLarge)
}

func (r *Reconciler) pdfAfterEPUBRefusal(
	ctx context.Context, rootPath string, file ScannedFile, inSeries bool,
) (store.ObservedBook, bool, error) {
	if !pdfLooksLike(ctx, rootPath, file) {
		return store.ObservedBook{}, false, nil
	}
	obs, err := r.observePDF(ctx, rootPath, file, inSeries)
	if err != nil {
		if isUnusablePDF(err) {
			return store.ObservedBook{}, false, nil
		}
		return store.ObservedBook{}, false, err
	}
	return obs, true, nil
}

func pdfLooksLike(_ context.Context, rootPath string, file ScannedFile) bool {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return false
	}
	defer root.Close()
	opened, err := root.OpenFile(file.RelativePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return pdfmeta.LooksLikePDF(opened, info.Size())
}

// pdfFilename is the name a PDF is catalogued under when the pass found it
// under a name that lied: only the extension moves, the relative path stays
// where the file actually is. A client that saves a download uses this name,
// and handing it "book.epub" for a PDF would make the reader try to open it as
// an EPUB.
func pdfFilename(relative string) string {
	base := path.Base(relative)
	ext := path.Ext(base)
	if strings.EqualFold(ext, pdfExtension) {
		return base
	}
	return strings.TrimSuffix(base, ext) + pdfExtension
}

func (r *Reconciler) observePDF(
	ctx context.Context, rootPath string, file ScannedFile, inSeries bool,
) (store.ObservedBook, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return store.ObservedBook{}, fmt.Errorf("%w: %s: %v", ErrRootMissing, rootPath, err)
	}
	defer root.Close()

	opened, err := root.OpenFile(file.RelativePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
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

	// Validate first: it reads the header and the two windows, so a broken,
	// encrypted or over-limit PDF is refused before the whole file is hashed.
	result, err := pdfmeta.Validate(ctx, opened, info.Size(), pdfmeta.DefaultLimits())
	if err != nil {
		return store.ObservedBook{}, err
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, opened); err != nil {
		return store.ObservedBook{}, err
	}
	// Read positionally, so the copy above leaving the offset at EOF does not
	// matter. A PDF is a real file like an EPUB, so it gets the KOReader
	// fingerprint the same way — leaving it empty made the first pass record
	// none and the next backfill invent one.
	fingerprint, err := workident.PartialMD5(opened, info.Size())
	if err != nil {
		return store.ObservedBook{}, err
	}

	obs := store.ObservedBook{
		RelativePath:     file.RelativePath,
		SizeBytes:        info.Size(),
		MTime:            info.ModTime().UTC(),
		ContentSHA256:    hex.EncodeToString(digest.Sum(nil)),
		PartialMD5:       fingerprint,
		OriginalFilename: pdfFilename(file.RelativePath),
		MediaType:        "application/pdf",
		Title:            result.Metadata.Title,
	}
	if author := result.Metadata.Author; author != "" {
		obs.Contributors = append(obs.Contributors, store.ObservedContributor{
			Name: author,
			Role: store.ContributorRoleAuthor,
		})
	}
	applyFilename(&obs, file.RelativePath, inSeries)
	return obs, nil
}
