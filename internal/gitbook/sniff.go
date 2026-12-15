package gitbook

import (
	"bytes"
	"io"
)

// archiveSignatures are the four-byte headers a ZIP archive may start with:
// a local file header, an empty archive, or a spanned marker.
var archiveSignatures = [][]byte{
	{'P', 'K', 0x03, 0x04},
	{'P', 'K', 0x05, 0x06},
	{'P', 'K', 0x07, 0x08},
}

// LooksLikeArchive reports whether these bytes could be the ZIP a bundle is
// carried in, without validating anything.
//
// It exists so a caller holding bytes whose name says something else can ask
// the cheap question first: "is this even an archive?" A file that does not
// begin with a ZIP signature cannot be a bundle, and answering that from four
// bytes is worth doing before a full validation reads the whole file to say
// the same thing.
//
// It is a floor, not a verdict. A ZIP that is not a bundle starts with the
// same four bytes, and only Validate can tell the difference.
func LooksLikeArchive(reader io.ReaderAt, size int64) bool {
	if reader == nil || size < 4 {
		return false
	}
	head := make([]byte, 4)
	if _, err := reader.ReadAt(head, 0); err != nil {
		return false
	}
	for _, signature := range archiveSignatures {
		if bytes.Equal(head, signature) {
			return true
		}
	}
	return false
}
