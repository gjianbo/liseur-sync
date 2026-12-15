package content

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
)

// placeFile writes a publication under the first name that is free.
//
// It is the loop Place used to hold inline, moved out so that Place reads as
// what it is: check the folder said yes, reuse a file this upload already
// wrote, otherwise write one. The rules are unchanged — O_EXCL so the kernel
// rather than a stat guarantees the name was free, and a half-copied file
// removed on failure, because a partial publication under a watched root is
// litter every later pass trips over.
func placeFile(
	ctx context.Context, root *os.Root, stem, suffix string, up Upload,
) (string, error) {
	for attempt := 0; attempt < maxNameAttempts; attempt++ {
		candidate := candidateName(stem, suffix, attempt)
		file, err := root.OpenFile(candidate,
			os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("content: create %q: %w", candidate, err)
		}
		if err := copyInto(ctx, file, up.Source); err != nil {
			file.Close()
			_ = root.Remove(candidate)
			return "", err
		}
		if err := file.Close(); err != nil {
			_ = root.Remove(candidate)
			return "", fmt.Errorf("content: close %q: %w", candidate, err)
		}
		return candidate, nil
	}
	return "", ErrNameExhausted
}
