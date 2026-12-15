# Upstream edits

This fork tracks `chmouel/liseur-sync` and merges it regularly, so the
Markdown-books work lives in new files wherever it can. This page lists the
edits that had to land in an upstream file, one line at a time, so a merge
conflict has an answer ready: keep the fork's line, or re-apply it.

The rule for this feature: **logic goes in a new file, upstream gets a
dispatch point.** If an edit below grows beyond what it says here, the logic
belongs in a new file instead.

## New files (no merge cost)

| Path | What it is |
|---|---|
| `internal/gitbook/gitbook.go` | the bundle contract: format constants, media type, manifest types |
| `internal/gitbook/validate.go` | bounded validation of an untrusted bundle |
| `internal/gitbook/validate_test.go` | shape cases for the validator |
| `internal/gitbook/clientbundle_test.go` | validates the archive the reader actually writes, from `testdata/` |
| `internal/content/gitbook.go` | bundle observation, kind dispatch, name reuse |
| `internal/content/place.go` | the write loop `Place` used to hold inline |
| `internal/api/uploadbundle.go` | which validator answers an upload |
| `internal/api/bundleentry.go` | media-type test and the OPDS filter |
| `internal/api/uploadbundle_test.go` | route-level tests for a bundle |
| `internal/workident/bundle.go` | "a bundle is identified by its digest alone", in one predicate |

## Edits to upstream files

| File | Where | Change |
|---|---|---|
| `internal/content/scan.go` | `scanDirectory`, the publication branch | `isPublicationName(name)` also accepts `isBundleName(name)` |
| `internal/content/pass.go` | imports | adds `internal/gitbook` |
| `internal/content/pass.go` | `Reconciler` | adds one field, `bundles gitbook.Limits`. Its zero value is not usable, and `bundleLimits` falls back to the package default, so every existing constructor keeps working |
| `internal/content/pass.go` | `reconcilePlain`, the unchanged-file branch | `r.fingerprintIfMissing(...)` becomes `r.fingerprintIfMissingFor(...)`, which skips bundles: a ZIP header is shared enough that a KOReader fingerprint could name two books alike |
| `internal/content/pass.go` | `reconcilePlain`, the read branch | `r.readBook(...)` becomes `r.readObservedBook(...)` plus an `isBook` check. An archive that is not a bundle is a complete observation of a file that is not a publication, so it neither completes nor breaks the pass |
| `internal/content/ingest.go` | imports | drops `strconv` and `syscall`, which the moved loop took with it |
| `internal/content/ingest.go` | `Upload` | adds `SHA256` and `Kind` |
| `internal/content/ingest.go` | `Ingest` | one line before the folder chooses how it writes: `refuseBundleInCalibre`. The refusal cannot live in `Place` alone, because a Calibre folder writes through `placeCalibre`, which never calls it |
| `internal/content/ingest.go` | `Place` | refuses a bundle for a Calibre folder, derives the stem and suffix from the kind, tries `reusePlacedFile` and then `placeFile`. The write loop itself moved to `place.go` |
| `internal/api/upload.go` | `spooledUpload` | adds `kind` |
| `internal/api/upload.go` | `spoolUpload` | the EPUB validation block becomes `s.inspectUpload(...)`, which picks the validator and owns the refusals |
| `internal/api/upload.go` | `ReceiveUpload` | the `content.Upload` it builds now carries `SHA256` and `Kind`; one more error mapping for `ErrBundleNotInCalibre` |
| `internal/api/opds.go` | `opdsBookEntries` | `books = withoutBundles(books)` |
| `internal/api/opds2.go` | `opds2Publications` | `books = withoutBundles(books)` |
| `internal/api/publication.go` | `HandlePublication` | a bundle answers `415` with a sentence about the format rather than `422` about a broken book |
| `internal/workident/identifiers.go` | `ForCatalogBook`, the title-author alias | skipped for a bundle: a GitBook and an EPUB of the same name are different books, and folding their works would move one reader's position into the other's file |
| `docs/openapi.yaml` | upload route | the accepted types, the bundle paragraph, the `422` reason |
| `docs/integrating.md` | catalog section | one section on what a bundle is and what a client must do with it |

## What a merge has to check

1. `pass.go` is where the risk is. Three edits sit inside `reconcilePlain`,
   and an upstream rewrite of that loop will conflict. The fork's version
   must keep: the dispatch call, the `fingerprintIfMissingFor` call and the
   `isBook` branch.
2. `ingest.go`'s `Place` keeps its contract — a refusal, a rooted write, the
   same errors. `placeFile` in `place.go` is the upstream loop verbatim; if
   upstream changes it, change `place.go` too.
3. `spoolUpload` collapsed a block into one call. If upstream adds a
   validation step, it belongs in `inspectUpload` rather than back in
   `upload.go`.
4. The two OPDS lines are one each. If upstream adds a third feed, it needs
   the same line.
