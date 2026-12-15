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
	if strings.EqualFold(path.Ext(filename), ".zip") {
		if _, err := gitbook.Validate(ctx, file, size, gitbook.DefaultLimits()); err != nil {
			if code, ok := gitbook.ErrorCode(err); ok {
				return "", epub.Metadata{}, uploadErr(
					http.StatusUnprocessableEntity,
					"that file is not a readable Markdown book bundle: "+string(code))
			}
			return "", epub.Metadata{}, uploadFailure(err)
		}
		// A bundle carries its own metadata in the manifest, which the
		// catalog gets from the pass. Nothing here can be written into a
		// Calibre OPF, and a Calibre folder is refused before this point.
		return content.KindBundle, epub.Metadata{}, nil
	}

	result, err := epub.Validate(ctx, file, size, s.Cfg.EPUBLimits())
	if err != nil {
		// Only a ValidationError is a statement about the file. A
		// cancelled request and a mistake in how this server called the
		// validator are this server's business, and answering 422 to
		// either tells the client its book was refused — which a client
		// that writes refusals down will believe permanently.
		if code, ok := epub.ErrorCode(err); ok {
			return "", epub.Metadata{}, uploadErr(
				http.StatusUnprocessableEntity,
				"that file is not a readable EPUB: "+string(code))
		}
		return "", epub.Metadata{}, uploadFailure(err)
	}
	return content.KindEPUB, result.Metadata, nil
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
