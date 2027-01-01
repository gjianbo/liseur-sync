//go:build unix

package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"syscall"
	"unicode"

	"github.com/chmouel/liseur-sync/internal/epub"
	"github.com/chmouel/liseur-sync/internal/gitbook"
	"github.com/chmouel/liseur-sync/internal/store"
)

// This file is the only place in the server that creates a file under a
// folder root, and it exists because of ADR-0023. Everything else here
// opens read-only and refuses symlinks, and that has not changed: a
// folder the administrator did not mark as accepting uploads is still
// untouchable, and even one that did is only ever *added* to. Nothing
// here modifies, renames or removes a file that was already there.

// ErrUploadsRefused is a folder that was not marked as accepting
// uploads. It is checked at the handler edge too; having it here means
// the guarantee does not depend on the caller remembering.
var ErrUploadsRefused = errors.New("content: folder does not accept uploads")

// ErrFolderReadOnly is a folder mounted read-only: the mount itself
// refuses every create, before ownership or mode come into play.
var ErrFolderReadOnly = errors.New("content: folder is mounted read-only")

// ErrFolderNotWritable is a folder the server's user cannot write to.
// Usually the host directory belongs to another uid or is mode 0555.
var ErrFolderNotWritable = errors.New("content: folder is not writable by the server user")

// ErrNameExhausted is a filename whose every collision candidate was
// taken. It means somebody is uploading the same title repeatedly, and
// answering is better than looping.
var ErrNameExhausted = errors.New("content: no free filename")

// maxNameAttempts bounds the " (2)", " (3)" walk. A hundred copies of
// one title is not a case worth serving.
const maxNameAttempts = 100

// Place writes a publication into a plain folder that accepts uploads
// and answers with its path relative to the root.
//
// The bytes come from a file the caller already validated somewhere
// outside every folder root, so a partial transfer was never visible to
// a pass. What happens here is the last step: create a file that was not
// there, with O_EXCL so the kernel rather than a stat guarantees it, and
// copy the bytes in. On any failure the new file is removed, because a
// half-copied EPUB under a watched root is litter that every future pass
// would trip over.
func Place(
	ctx context.Context, folder store.Folder, up Upload,
) (string, error) {
	if !folder.AcceptsUploads {
		return "", ErrUploadsRefused
	}
	root, err := os.OpenRoot(folder.RootPath)
	if err != nil {
		return "", fmt.Errorf("content: open root: %w", err)
	}
	defer root.Close()

	if err := refuseUnsupportedInCalibre(folder, up); err != nil {
		return "", err
	}
	stem := bookStem(up)
	suffix := bundleSuffix(up)
	// A retry whose first response was lost must not write a second copy of
	// bytes that are already here: the catalog cannot answer that question
	// yet, because nothing has catalogued them.
	if reused, ok := reusePlacedFile(ctx, root, stem, suffix, up); ok {
		return reused, nil
	}
	return placeFile(ctx, root, stem, suffix, up)
}

// copyInto streams and then syncs. The sync is what makes the file
// durable before a pass is told to go and look at it: a reconcile that
// read a file the page cache had not written yet would record a size and
// mtime the disk does not agree with.
func copyInto(ctx context.Context, dst *os.File, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("content: write publication: %w", err)
	}
	if err := dst.Sync(); err != nil {
		return fmt.Errorf("content: sync publication: %w", err)
	}
	return nil
}

// SanitizeBookFilename turns whatever a publication calls itself into a
// filename this server is willing to create.
//
// It is deliberately strict rather than clever. A name is a convenience
// — the catalog reads the file's own metadata afterwards and does not
// care what the file is called — so anything doubtful is replaced rather
// than escaped, and a name that survives to nothing becomes "book".
func SanitizeBookFilename(name string) string {
	name = trimPublicationExtension(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == 0:
			b.WriteRune('-')
		case unicode.IsControl(r):
			// Dropped rather than replaced: a control character is not
			// a character somebody meant to type.
		case r < 0x20:
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.Trim(out, ".")
	out = strings.TrimSpace(out)
	if out == "" {
		return "book"
	}
	// A long name is a real failure on most filesystems, and 120 bytes
	// leaves room for a collision suffix and the extension inside the
	// usual 255-byte limit.
	if len(out) > 120 {
		out = strings.ToValidUTF8(out[:120], "")
		out = strings.TrimSpace(out)
		if out == "" {
			return "book"
		}
	}
	return out
}

func trimPublicationExtension(name string) string {
	ext := path.Ext(name)
	switch strings.ToLower(ext) {
	case publicationExtension, pdfExtension, bundleExtension:
		return strings.TrimSuffix(name, ext)
	default:
		return name
	}
}

// BookFilenameFrom builds the base filename for an uploaded publication:
// "Author - Title" where both are known, and whatever is known where one
// is not. The uploaded filename is the fallback, because a publication
// with no usable metadata still came from somewhere with a name.
func BookFilenameFrom(title, author, uploaded string) string {
	title = strings.TrimSpace(title)
	author = strings.TrimSpace(author)
	switch {
	case title != "" && author != "":
		return author + " - " + title
	case title != "":
		return title
	case author != "":
		return author
	default:
		return path.Base(strings.TrimSpace(uploaded))
	}
}

// Upload is one publication on its way into a folder, already validated
// and already spooled somewhere outside every folder root.
//
// It carries the publication's own metadata because a Calibre folder
// needs it: there, adding a book means writing rows, and the rows say
// what the EPUB says. A plain folder uses only Base.
type Upload struct {
	Source io.Reader
	Size   int64
	// SHA256 is the hex digest of exactly the bytes Source will produce. It
	// is what lets a retried upload recognise the file its first attempt
	// already wrote, at a moment when the catalog holds no row for it yet.
	SHA256 string
	// Kind is what the validator accepted. A bundle is written with the
	// extension a scan looks for, whatever the request called it.
	Kind PublicationKind
	// Base is the filename to build from, for a plain folder.
	Base string
	// Meta is the publication's declared metadata, for a Calibre folder.
	Meta epub.Metadata
	// Cover is the publication's cover as JPEG bytes, or nil.
	Cover []byte
}

// Ingester places a publication and then reconciles the folder it went
// into, which is the whole of ADR-0023's write path: the catalog is
// still written by a pass and only by a pass, so an uploaded book and a
// book somebody copied in by hand are the same kind of thing.
type Ingester struct{ rec *Reconciler }

// NewIngester wraps the reconciler the watcher already uses. A pass is
// idempotent, so the two firing at once is not a problem worth locking
// against.
func NewIngester(rec *Reconciler) *Ingester { return &Ingester{rec: rec} }

// BundleLimits is what the upload route validates a bundle against before a
// folder is chosen, so it asks the same question the pass will ask afterwards.
// An ingester with no reconciler behind it — a test double, a disabled route
// — answers with the package defaults rather than refusing everything.
func (i *Ingester) BundleLimits() gitbook.Limits {
	if i == nil || i.rec == nil {
		return gitbook.DefaultLimits()
	}
	return i.rec.BundleLimits()
}

// Ingest writes the publication into the folder and reads the folder
// back.
//
// Which of the two write paths runs is the folder's kind and nothing
// else. A plain folder gets a file; a Calibre folder gets a Calibre
// book, because a file alone would not be one (ADR-0022).
//
// The reconcile error is deliberately not returned. By the time it runs
// the bytes are on the disk and durable, so a pass that failed — or that
// rules 1 and 2 stopped from concluding anything — has not lost the
// upload. The watcher will come back to it. What the caller needs to
// know is whether the file landed, and that is what the error says.
func (i *Ingester) Ingest(
	ctx context.Context, folder store.Folder, up Upload,
) (string, error) {
	// Before the folder decides how it writes: a Calibre library writes
	// through its own path, so a refusal kept inside Place never ran.
	if err := refuseUnsupportedInCalibre(folder, up); err != nil {
		return "", err
	}
	place := Place
	if folder.Kind == store.FolderCalibre {
		place = placeCalibre
	}
	relative, err := place(ctx, folder, up)
	if err != nil {
		return "", classifyPlaceError(err)
	}
	_, _ = i.rec.Reconcile(ctx, folder)
	return relative, nil
}

// classifyPlaceError keeps the cause of a failed write distinguishable
// at the handler edge, where a read-only mount and a permission problem
// otherwise both collapse into one unhelpful 500.
func classifyPlaceError(err error) error {
	switch {
	case errors.Is(err, ErrUploadsRefused), errors.Is(err, ErrBundleNotInCalibre), errors.Is(err, ErrPDFNotInCalibre):
		return err
	case errors.Is(err, syscall.EROFS):
		return fmt.Errorf("%w: %w", ErrFolderReadOnly, err)
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return fmt.Errorf("%w: %w", ErrFolderNotWritable, err)
	default:
		return err
	}
}

// Remove deletes a book's file from its folder, the mirror of Ingest
// and the other half of what this type is for: it is the one place the
// server writes under a folder root, in either direction.
//
// Unlike Ingest it does not ask for a pass. An upload needs one because
// a pass is the only thing that writes the catalog; a delete does not,
// because the caller removes the row itself in the same breath. A pass
// run here would run between the two and see a file gone whose row is
// still there, and mark missing a book that is about to be deleted.
func (i *Ingester) Remove(
	ctx context.Context, folder store.Folder, book store.CatalogBook,
) error {
	return Remove(ctx, folder, book)
}
