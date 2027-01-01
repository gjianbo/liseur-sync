package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/chmouel/liseur-sync/internal/content"
	"github.com/chmouel/liseur-sync/internal/epub"
	"github.com/chmouel/liseur-sync/internal/gitbook"
	pdfmeta "github.com/chmouel/liseur-sync/internal/pdf"
)

// inspectUpload decides what an uploaded file is by asking the validator
// that fits its name.
//
// The name is the only thing a handler has before reading the bytes, and it
// is a claim rather than a fact — which is why each validator is asked to
// prove it. A file that calls itself a zip and is not a bundle is refused
// rather than handed to the EPUB parser: the two formats are unrelated, and
// guessing at a second try would tell a reader their book was bad when their
// export was merely named oddly.
//
// The bundle limits are the package defaults. They are not configurable yet
// because nothing has needed to change them; a deployment that does can gain
// a setting without moving this decision.
func (s *Server) inspectUpload(
	ctx context.Context, file *os.File, size int64, filename string,
) (content.PublicationKind, epub.Metadata, error) {
	limits := s.bundleLimits()
	if strings.EqualFold(path.Ext(filename), ".zip") {
		if _, err := gitbook.Validate(ctx, file, size, limits); err != nil {
			return "", epub.Metadata{}, uploadBundleFailure(err)
		}
		// A bundle carries its own metadata in the manifest, which the
		// catalog gets from the pass. Nothing here can be written into a
		// Calibre OPF, and a Calibre folder is refused before this point.
		return content.KindBundle, epub.Metadata{}, nil
	}
	if strings.EqualFold(path.Ext(filename), ".pdf") || pdfmeta.LooksLikePDF(file, size) {
		result, err := pdfmeta.Validate(ctx, file, size, pdfmeta.Limits{MaxBytes: s.Cfg.Content.MaxUploadBytes})
		if err != nil {
			return "", epub.Metadata{}, uploadPDFFailure(err)
		}
		return content.KindPDF, epub.Metadata{Title: result.Metadata.Title, Contributors: pdfAuthors(result.Metadata.Author)}, nil
	}

	result, err := epub.Validate(ctx, file, size, s.Cfg.EPUBLimits())
	if err != nil {
		// Only a ValidationError is a statement about the file. A
		// cancelled request and a mistake in how this server called the
		// validator are this server's business, and answering 422 to
		// either tells the client its book was refused — which a client
		// that writes refusals down will believe permanently.
		if code, ok := epub.ErrorCode(err); ok {
			// A refusal by content is about the bytes, and one kind of file
			// is a book the parser cannot see: a bundle exported under a
			// book's name. The four-byte check comes first because the
			// answer is almost always no.
			if bundled, bundleErr := s.inspectArchive(ctx, file, size, limits); bundled {
				return content.KindBundle, epub.Metadata{}, nil
			} else if bundleErr != nil {
				return "", epub.Metadata{}, bundleErr
			}
			return "", epub.Metadata{}, uploadErr(
				http.StatusUnprocessableEntity,
				"that file is not a readable EPUB: "+string(code))
		}
		return "", epub.Metadata{}, uploadFailure(err)
	}
	return content.KindEPUB, result.Metadata, nil
}

// inspectArchive asks the second question a refused EPUB leaves open: are
// these bytes a Markdown bundle under a name that lied?
//
// This is the upload half of the same dispatch the pass makes. Without it a
// reader that exports a bundle as "book.epub" was refused with a 422 about
// EPUB, which is a true statement about the name and a false one about the
// book — and the file it made would be catalogued by a pass that could not
// open it either.
func (s *Server) inspectArchive(
	ctx context.Context, file *os.File, size int64, limits gitbook.Limits,
) (bool, error) {
	if !gitbook.LooksLikeArchive(file, size) {
		return false, nil
	}
	if _, err := gitbook.Validate(ctx, file, size, limits); err != nil {
		if _, isContent := gitbook.ErrorCode(err); isContent {
			// A ZIP that is not a bundle either: the EPUB refusal stands.
			return false, nil
		}
		return false, uploadFailure(err)
	}
	return true, nil
}

// bundleLimits is the limit set a bundle is validated against here.
//
// It comes from the ingester rather than from the package defaults so this
// route and the pass that catalogues the file agree on what a bundle may be;
// two answers would let a file in through this door and have the scan reject
// it a moment later.
func (s *Server) bundleLimits() gitbook.Limits {
	if s.Ingest == nil {
		return gitbook.DefaultLimits()
	}
	return s.Ingest.BundleLimits()
}

// uploadBundleFailure is the answer to a bundle validation that did not
// accept the file. A content error is the client's to fix; anything else is
// this server's, and the two must not be confused.
func uploadBundleFailure(err error) error {
	if code, ok := gitbook.ErrorCode(err); ok {
		return uploadErr(
			http.StatusUnprocessableEntity,
			"that file is not a readable Markdown book bundle: "+string(code))
	}
	return uploadFailure(err)
}

func uploadPDFFailure(err error) error {
	switch {
	case errors.Is(err, pdfmeta.ErrEncrypted):
		return uploadErr(http.StatusUnprocessableEntity, "that PDF is encrypted and cannot be imported")
	case errors.Is(err, pdfmeta.ErrTooLarge):
		return uploadErr(http.StatusRequestEntityTooLarge, "that PDF is too large")
	case errors.Is(err, pdfmeta.ErrInvalid):
		return uploadErr(http.StatusUnprocessableEntity, "that file is not a readable PDF")
	default:
		return uploadFailure(err)
	}
}

func pdfAuthors(author string) []epub.Contributor {
	author = strings.TrimSpace(author)
	if author == "" {
		return nil
	}
	return []epub.Contributor{{Name: author, Role: "aut"}}
}

// uploadFailure is the answer to a validation that did not finish. A
// cancellation is nginx's 499: there is nobody left to read it, and it
// belongs in neither range a client treats as a verdict.
func uploadFailure(err error) error {
	if errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) {
		return uploadErr(clientClosedRequest, "the upload was cancelled")
	}
	slog.Error("upload: could not validate", "err", err)
	return uploadErr(http.StatusInternalServerError,
		"the upload could not be checked")
}
