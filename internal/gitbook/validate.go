package gitbook

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// Code is a stable bundle validation error code, in the same shape as the
// EPUB validator's: a client is told a code it can record, never a parser
// message it would have to interpret.
type Code string

const (
	CodeInvalidBundle Code = "invalid_bundle"
	CodeUnsafeArchive Code = "unsafe_archive"
	CodeArchiveLimits Code = "archive_limits"
	CodeUnsupported   Code = "unsupported_bundle"
)

// ErrInvalidValidationInput reports a bad caller rather than a bad file.
// It is separate so a handler can answer 500 to its own mistake and 422
// only to the upload.
var ErrInvalidValidationInput = errors.New("gitbook: invalid validation input")

// ValidationError classifies a content failure without exposing parser
// details.
type ValidationError struct {
	Code Code
	Err  error
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("gitbook validation %s: %v", e.Code, e.Err)
}

func (e *ValidationError) Unwrap() error { return e.Err }

// ErrorCode reports whether err is a statement about the file.
func ErrorCode(err error) (Code, bool) {
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		return "", false
	}
	return validationErr.Code, true
}

func fail(code Code, err error) error {
	return &ValidationError{Code: code, Err: err}
}

// Limits bounds one validation. The numbers are smaller than the EPUB
// validator's on purpose: a GitBook is a tree of text files and images, and
// a bundle larger than this is either not one or is trying to be something
// else.
type Limits struct {
	MaxEntries           int
	MaxManifestBytes     int64
	MaxEntryBytes        int64
	MaxUncompressedBytes int64
	MaxCompressionRatio  uint64
}

// DefaultLimits returns the server's bundle limits.
func DefaultLimits() Limits {
	return Limits{
		MaxEntries:           20_000,
		MaxManifestBytes:     2 << 20,
		MaxEntryBytes:        64 << 20,
		MaxUncompressedBytes: 1 << 30,
		MaxCompressionRatio:  1_000,
	}
}

// Validate checks that a limit set is usable.
func (l Limits) Validate() error {
	switch {
	case l.MaxEntries <= 0:
		return errors.New("MaxEntries must be positive")
	case l.MaxManifestBytes <= 0, l.MaxEntryBytes <= 0,
		l.MaxUncompressedBytes <= 0, l.MaxCompressionRatio == 0:
		return errors.New("limits must be positive")
	case l.MaxEntryBytes > l.MaxUncompressedBytes:
		return errors.New("MaxEntryBytes exceeds MaxUncompressedBytes")
	}
	return nil
}

// Validate reads a bundle and reports what the catalog needs, without
// extracting it anywhere.
//
// Every entry is drained through a bounded reader rather than trusted from
// the ZIP directory: a central directory may claim a size the compressed
// stream does not deliver, and the decompression is the part that costs.
// The whole archive is walked even though only the manifest is parsed,
// because a bundle is untrusted input from a phone and the only safe moment
// to discover that entry 9,000 is a bomb is before it is catalogued.
func Validate(
	ctx context.Context,
	reader io.ReaderAt,
	size int64,
	limits Limits,
) (Result, error) {
	if ctx == nil || reader == nil || size < 0 {
		return Result{}, ErrInvalidValidationInput
	}
	if err := limits.Validate(); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidValidationInput, err)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	archive, err := zip.NewReader(reader, size)
	if err != nil {
		if errors.Is(err, zip.ErrInsecurePath) {
			return Result{}, fail(CodeUnsafeArchive, err)
		}
		return Result{}, fail(CodeInvalidBundle, err)
	}
	if len(archive.File) == 0 {
		return Result{}, fail(CodeInvalidBundle, errors.New("the bundle is empty"))
	}
	if len(archive.File) > limits.MaxEntries {
		return Result{}, fail(CodeArchiveLimits,
			fmt.Errorf("the bundle has more than %d entries", limits.MaxEntries))
	}

	entries := make(map[string]*zip.File, len(archive.File))
	var expanded int64
	for _, file := range archive.File {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		isDir := strings.HasSuffix(file.Name, "/")
		name, err := safeArchivePath(strings.TrimSuffix(file.Name, "/"))
		if err != nil {
			return Result{}, fail(CodeUnsafeArchive, err)
		}
		if isDir {
			// A directory entry holds no bytes. Refusing one would make a
			// bundle packed by a different tool unreadable for no gain.
			continue
		}
		if _, duplicate := entries[name]; duplicate {
			return Result{}, fail(CodeInvalidBundle,
				fmt.Errorf("duplicate entry %q", name))
		}
		entries[name] = file

		written, err := drainEntry(ctx, file, limits.MaxEntryBytes)
		if err != nil {
			return Result{}, err
		}
		if ratioExceeds(file.UncompressedSize64, file.CompressedSize64,
			limits.MaxCompressionRatio) {
			return Result{}, fail(CodeArchiveLimits,
				fmt.Errorf("entry %q compresses beyond the ratio limit", name))
		}
		expanded += int64(written)
		if expanded > limits.MaxUncompressedBytes {
			return Result{}, fail(CodeArchiveLimits, errors.New(
				"the bundle expands beyond the limit"))
		}
	}

	manifestEntry, ok := entries[ManifestEntry]
	if !ok {
		return Result{}, fail(CodeInvalidBundle,
			fmt.Errorf("%s is missing", ManifestEntry))
	}
	raw, err := readEntry(ctx, manifestEntry, limits.MaxManifestBytes)
	if err != nil {
		return Result{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Result{}, fail(CodeInvalidBundle,
			fmt.Errorf("%s is not readable JSON: %w", ManifestEntry, err))
	}
	if manifest.Format != Format {
		return Result{}, fail(CodeUnsupported,
			fmt.Errorf("format %q is not %q", manifest.Format, Format))
	}
	if manifest.Version != FormatVersion {
		return Result{}, fail(CodeUnsupported,
			fmt.Errorf("version %d is not %d", manifest.Version, FormatVersion))
	}
	if err := checkManifestEntries(manifest, entries); err != nil {
		return Result{}, err
	}

	cover := ""
	if manifest.Cover != "" {
		cover = AssetsDir + "/" + manifest.Cover
	}
	return Result{
		Metadata: Metadata{
			Title:       strings.TrimSpace(manifest.Title),
			Author:      strings.TrimSpace(manifest.Author),
			CoverPath:   cover,
			Fingerprint: manifest.SourceFingerprint,
			Chapters:    len(manifest.Chapters),
			Renderer:    manifest.Renderer,
		},
		Manifest: manifest,
	}, nil
}

// checkManifestEntries is the part that makes a bundle a book rather than a
// zip with a JSON file in it: every path the manifest names has to exist.
//
// SUMMARY.md is deliberately not required. GitBook builds a book from one
// when it is there and otherwise walks the top level of the directory, so a
// tree a reader imported without a SUMMARY is still a book to the reader
// that exported it — and the reader is the renderer. Requiring the file
// here would refuse the bundle of every book its owner never hand-ordered,
// and the manifest already answers what this server needs: which source
// file each chapter came from, in which order, under which title.
func checkManifestEntries(manifest Manifest, entries map[string]*zip.File) error {
	if len(manifest.Chapters) == 0 {
		return fail(CodeInvalidBundle, errors.New("the bundle has no chapters"))
	}
	seen := make(map[string]struct{}, len(manifest.Chapters))
	for index, chapter := range manifest.Chapters {
		sourcePath, err := safeRelativePath(chapter.Path)
		if err != nil {
			return fail(CodeInvalidBundle,
				fmt.Errorf("chapter %d: %w", index, err))
		}
		htmlPath, err := safeRelativePath(chapter.HTML)
		if err != nil {
			return fail(CodeInvalidBundle,
				fmt.Errorf("chapter %d: %w", index, err))
		}
		if _, duplicate := seen[sourcePath]; duplicate {
			return fail(CodeInvalidBundle,
				fmt.Errorf("chapter %d repeats %q", index, sourcePath))
		}
		seen[sourcePath] = struct{}{}
		if _, ok := entries[SourceDir+"/"+sourcePath]; !ok {
			return fail(CodeInvalidBundle, fmt.Errorf(
				"chapter %d names %s/%s, which is not in the bundle",
				index, SourceDir, sourcePath))
		}
		if _, ok := entries[HTMLDir+"/"+htmlPath]; !ok {
			return fail(CodeInvalidBundle, fmt.Errorf(
				"chapter %d names %s/%s, which is not in the bundle",
				index, HTMLDir, htmlPath))
		}
	}
	for _, asset := range manifest.Assets {
		assetPath, err := safeRelativePath(asset.Path)
		if err != nil {
			return fail(CodeInvalidBundle, fmt.Errorf("asset: %w", err))
		}
		if _, ok := entries[AssetsDir+"/"+assetPath]; !ok {
			return fail(CodeInvalidBundle, fmt.Errorf(
				"asset %s/%s is not in the bundle", AssetsDir, assetPath))
		}
	}
	if manifest.Cover != "" {
		coverPath, err := safeRelativePath(manifest.Cover)
		if err != nil {
			return fail(CodeInvalidBundle, fmt.Errorf("cover: %w", err))
		}
		if _, ok := entries[AssetsDir+"/"+coverPath]; !ok {
			return fail(CodeInvalidBundle, fmt.Errorf(
				"cover %s/%s is not in the bundle", AssetsDir, coverPath))
		}
	}
	return nil
}

// safeArchivePath refuses a name that could address something outside the
// archive. It is the same rule the EPUB validator applies, for the same
// reason: the name is attacker-controlled until proven otherwise.
func safeArchivePath(name string) (string, error) {
	if name == "" || strings.ContainsRune(name, 0) ||
		strings.Contains(name, "\\") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") ||
		clean != name {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	return clean, nil
}

// safeRelativePath is the same rule for a path a manifest names, which is
// relative to its own directory and never to the archive root.
func safeRelativePath(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("a path is empty")
	}
	return safeArchivePath(name)
}

func ratioExceeds(uncompressed, compressed, limit uint64) bool {
	if uncompressed == 0 {
		return false
	}
	if compressed == 0 {
		return true
	}
	quotient := uncompressed / compressed
	return quotient > limit ||
		(quotient == limit && uncompressed%compressed != 0)
}

type contextReader struct {
	ctx context.Context
	src io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(buffer)
}

// drainEntry decompresses one entry to nowhere, counting what it produced.
func drainEntry(ctx context.Context, file *zip.File, maxBytes int64) (uint64, error) {
	reader, err := file.Open()
	if err != nil {
		return 0, fail(CodeInvalidBundle, err)
	}
	defer reader.Close()
	written, err := io.Copy(io.Discard,
		io.LimitReader(contextReader{ctx: ctx, src: reader}, maxBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return 0, ctxErr
		}
		return 0, fail(CodeInvalidBundle, err)
	}
	if written > maxBytes {
		return 0, fail(CodeArchiveLimits,
			fmt.Errorf("entry %q is larger than %d bytes", file.Name, maxBytes))
	}
	return uint64(written), nil
}

// readEntry returns one entry's bytes, bounded.
func readEntry(ctx context.Context, file *zip.File, maxBytes int64) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, fail(CodeInvalidBundle, err)
	}
	defer reader.Close()
	data, err := io.ReadAll(
		io.LimitReader(contextReader{ctx: ctx, src: reader}, maxBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fail(CodeInvalidBundle, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fail(CodeArchiveLimits,
			fmt.Errorf("entry %q is larger than %d bytes", file.Name, maxBytes))
	}
	return data, nil
}
