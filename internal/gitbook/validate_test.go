package gitbook

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// bundleBuilder writes a valid bundle and lets a test break one thing about
// it. Every case starts from something this server would accept, so a
// failure names the change and not the fixture.
type bundleBuilder struct {
	t        *testing.T
	manifest Manifest
	// rawManifest replaces the encoded manifest, so a case can write JSON
	// this package's own struct would never produce — which is the only way
	// to test what another implementation's encoder did.
	rawManifest *string
	entries     map[string]string
	dropped     map[string]bool
	// extra entries are appended after the named ones, so a case can write
	// the same name twice — which a map cannot express and a hostile
	// archive can.
	extra []bundleEntry
}

type bundleEntry struct {
	name    string
	content string
}

func newBundle(t *testing.T) *bundleBuilder {
	t.Helper()
	return &bundleBuilder{
		t: t,
		manifest: Manifest{
			Format:            Format,
			Version:           FormatVersion,
			Renderer:          "flexmark-0.64.8",
			SourceFingerprint: "0f1e2d3c4b5a6978",
			Title:             "Harness Engineering",
			Author:            "Ada Lovelace",
			Cover:             "cover.png",
			Chapters: []Chapter{
				{Path: "intro.md", HTML: "intro.md.html", Title: "Intro", Level: 0, Order: 0},
				{Path: "deploy/run.md", HTML: "deploy/run.md.html", Title: "Run", Level: 1, Order: 1},
			},
			Assets: []Asset{{Path: "cover.png", Type: "image/png"}},
		},
		entries: map[string]string{
			"source/SUMMARY.md":             "- [Intro](intro.md)\n  - [Run](deploy/run.md)\n",
			"source/intro.md":               "# Intro\n",
			"source/deploy/run.md":          "# Run\n",
			"html/intro.md.html":            "<h1>Intro</h1>",
			"html/deploy/run.md.html":       "<h1>Run</h1>",
			"assets/cover.png":              "\x89PNG",
			"source/book.json":              `{"title":"Harness Engineering"}`,
			"html/deploy/run.md.html.extra": "kept",
		},
		dropped: map[string]bool{},
	}
}

// set replaces the manifest wholesale, for a case that needs an invalid one.
func (b *bundleBuilder) set(m Manifest) *bundleBuilder {
	b.manifest = m
	return b
}

// edit changes the manifest in place and keeps the rest of the fixture.
func (b *bundleBuilder) edit(change func(*Manifest)) *bundleBuilder {
	change(&b.manifest)
	return b
}

func (b *bundleBuilder) put(name, content string) *bundleBuilder {
	b.entries[name] = content
	return b
}

func (b *bundleBuilder) drop(names ...string) *bundleBuilder {
	for _, name := range names {
		b.dropped[name] = true
	}
	return b
}

// dup writes one more entry under a name the fixture may already use. A ZIP
// directory allows it, so a validator has to decide what it means.
func (b *bundleBuilder) dup(name, content string) *bundleBuilder {
	b.extra = append(b.extra, bundleEntry{name: name, content: content})
	return b
}

// manifestJSON replaces the manifest wholesale.
func (b *bundleBuilder) manifestJSON(text string) *bundleBuilder {
	b.rawManifest = &text
	return b
}

func (b *bundleBuilder) bytes() []byte {
	b.t.Helper()
	var raw []byte
	if b.rawManifest != nil {
		raw = []byte(*b.rawManifest)
	} else {
		encoded, err := json.Marshal(b.manifest)
		if err != nil {
			b.t.Fatalf("marshal manifest: %v", err)
		}
		raw = encoded
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	names := make([]string, 0, len(b.entries)+1)
	for name := range b.entries {
		names = append(names, name)
	}
	names = append(names, ManifestEntry)
	for _, name := range names {
		if b.dropped[name] {
			continue
		}
		entry, err := writer.Create(name)
		if err != nil {
			b.t.Fatalf("create %s: %v", name, err)
		}
		content := b.entries[name]
		if name == ManifestEntry {
			if _, err := entry.Write(raw); err != nil {
				b.t.Fatalf("write manifest: %v", err)
			}
			continue
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			b.t.Fatalf("write %s: %v", name, err)
		}
	}
	for _, item := range b.extra {
		entry, err := writer.Create(item.name)
		if err != nil {
			b.t.Fatalf("create %s: %v", item.name, err)
		}
		if _, err := entry.Write([]byte(item.content)); err != nil {
			b.t.Fatalf("write %s: %v", item.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		b.t.Fatalf("close zip: %v", err)
	}
	return buffer.Bytes()
}

func validateBytes(t *testing.T, data []byte) (Result, error) {
	t.Helper()
	return Validate(context.Background(), bytes.NewReader(data), int64(len(data)),
		DefaultLimits())
}

func TestValidateAcceptsAReaderExportedBundle(t *testing.T) {
	result, err := validateBytes(t, newBundle(t).bytes())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if result.Metadata.Title != "Harness Engineering" {
		t.Errorf("title = %q", result.Metadata.Title)
	}
	if result.Metadata.Author != "Ada Lovelace" {
		t.Errorf("author = %q", result.Metadata.Author)
	}
	if result.Metadata.Chapters != 2 {
		t.Errorf("chapters = %d, want 2", result.Metadata.Chapters)
	}
	if result.Metadata.CoverPath != "assets/cover.png" {
		t.Errorf("cover = %q", result.Metadata.CoverPath)
	}
	if result.Metadata.Fingerprint != "0f1e2d3c4b5a6978" {
		t.Errorf("fingerprint = %q", result.Metadata.Fingerprint)
	}
}

// TestValidateAcceptsABundleWithNoSummary is the rule GitBook itself applies:
// a tree with no SUMMARY.md is a book whose chapters are what the top level
// holds. The manifest already says which those are, in which order, under
// which title, so requiring the file would refuse every book nobody
// hand-ordered while proving nothing about the bytes.
func TestValidateAcceptsABundleWithNoSummary(t *testing.T) {
	result, err := validateBytes(t, newBundle(t).drop("source/SUMMARY.md").bytes())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if result.Metadata.Chapters != 2 {
		t.Errorf("chapters = %d, want 2", result.Metadata.Chapters)
	}
}

func TestValidateKeepsTheChapterOrderTheReaderWrote(t *testing.T) {
	result, err := validateBytes(t, newBundle(t).bytes())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	got := []string{
		result.Manifest.Chapters[0].Path,
		result.Manifest.Chapters[1].Path,
	}
	want := []string{"intro.md", "deploy/run.md"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("chapter %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestValidateRejects covers the shape failures. Each case starts from a
// valid bundle, so a failure is about the one thing it changed.
func TestValidateRejects(t *testing.T) {
	cases := []struct {
		name   string
		build  func(*bundleBuilder) *bundleBuilder
		code   Code
		reason string
	}{
		{
			name: "no manifest",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.drop(ManifestEntry)
			},
			code: CodeInvalidBundle, reason: "the manifest is what makes it a bundle",
		},
		{
			name: "wrong format",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.edit(func(m *Manifest) { m.Format = "epub" })
			},
			code: CodeUnsupported, reason: "another format's bundle is not ours to read",
		},
		{
			name: "future version",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.edit(func(m *Manifest) { m.Version = 2 })
			},
			code: CodeUnsupported, reason: "entries may mean something else in v2",
		},
		{
			name: "chapter html missing",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.drop("html/intro.md.html")
			},
			code: CodeInvalidBundle, reason: "a chapter with no HTML cannot be shown",
		},
		{
			name: "chapter source missing",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.drop("source/intro.md")
			},
			code: CodeInvalidBundle, reason: "the Markdown is what a re-render needs",
		},
		{
			name: "no chapters",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.edit(func(m *Manifest) { m.Chapters = nil })
			},
			code: CodeInvalidBundle, reason: "a book with no chapter is not one",
		},
		{
			name: "chapter path escapes",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.edit(func(m *Manifest) {
					m.Chapters[0].Path = "../../etc/passwd"
				})
			},
			code: CodeInvalidBundle, reason: "manifest paths are untrusted too",
		},
		{
			name: "chapter path repeats",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.edit(func(m *Manifest) {
					m.Chapters[1].Path = m.Chapters[0].Path
				})
			},
			code: CodeInvalidBundle, reason: "two chapters, one identity",
		},
		{
			name: "asset missing",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.drop("assets/cover.png")
			},
			code: CodeInvalidBundle, reason: "a declared asset has to be there",
		},
		{
			name: "cover outside assets",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.edit(func(m *Manifest) { m.Cover = "../source/intro.md" })
			},
			code: CodeInvalidBundle, reason: "the cover is a path, not a pointer",
		},
		{
			name: "archive path escapes",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.put("../escape.md", "x")
			},
			code: CodeUnsafeArchive, reason: "an entry name can address anything",
		},
		{
			name: "duplicate entry",
			build: func(b *bundleBuilder) *bundleBuilder {
				return b.dup("source/intro.md", "second copy")
			},
			code: CodeInvalidBundle, reason: "one name, one entry",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			data := testCase.build(newBundle(t)).bytes()
			_, err := validateBytes(t, data)
			if err == nil {
				t.Fatalf("Validate accepted a bundle with %s", testCase.reason)
			}
			code, ok := ErrorCode(err)
			if !ok {
				t.Fatalf("error %v is not a ValidationError", err)
			}
			if code != testCase.code {
				t.Fatalf("code = %q, want %q (%v)", code, testCase.code, err)
			}
		})
	}
}

// TestValidateRejectsNumbersWrittenAsStrings is a contract test with a real
// bug behind it.
//
// The reader's exporter once quoted `version`, `level` and `order` — its own
// `optInt` accepts a quoted number, so its round-trip test passed while every
// upload was refused here with "cannot unmarshal string into Go struct field".
// A manifest is a wire format; whoever writes it next needs a test that says
// numbers are numbers.
func TestValidateRejectsNumbersWrittenAsStrings(t *testing.T) {
	quoted := `{"format":"liseur-gitbook","version":"1","title":"T","chapters":[
		{"path":"intro.md","html":"intro.md.html","level":"0","order":"0"}]}`
	_, err := validateBytes(t, newBundle(t).manifestJSON(quoted).bytes())
	if err == nil {
		t.Fatal("a quoted version was accepted")
	}
	if code, ok := ErrorCode(err); !ok || code != CodeInvalidBundle {
		t.Fatalf("code = %q, ok = %v, err = %v", code, ok, err)
	}
}

// TestValidateAcceptsTheShapesAnExporterProduces pins the manifest the reader
// writes: numbers bare, optional author and cover, assets declared by name.
func TestValidateAcceptsTheShapesAnExporterProduces(t *testing.T) {
	exact := `{"format":"liseur-gitbook","version":1,"renderer":"flexmark",` +
		`"source_fingerprint":"0123456789abcdef","title":"Harness Engineering",` +
		`"author":"Ada Lovelace","chapters":[` +
		`{"path":"intro.md","html":"intro.md.html","title":"Intro","level":0,"order":0}],` +
		`"assets":[{"path":"cover.png","type":"image/png"}]}`
	data := newBundle(t).
		edit(func(m *Manifest) {
			m.Chapters = []Chapter{{Path: "intro.md", HTML: "intro.md.html"}}
			m.Assets = []Asset{{Path: "cover.png", Type: "image/png"}}
			m.Cover = ""
		}).
		manifestJSON(exact).
		bytes()
	result, err := validateBytes(t, data)
	if err != nil {
		t.Fatalf("the reader's own manifest was refused: %v", err)
	}
	if result.Metadata.Chapters != 1 {
		t.Fatalf("chapters = %d", result.Metadata.Chapters)
	}
}

func TestValidateRefusesAnEmptyArchive(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	if err := writer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data := buffer.Bytes()
	if _, err := validateBytes(t, data); err == nil {
		t.Fatal("Validate accepted an empty archive")
	}
}

func TestValidateRefusesANonZip(t *testing.T) {
	data := []byte("this is not an archive at all")
	_, err := validateBytes(t, data)
	code, ok := ErrorCode(err)
	if !ok || code != CodeInvalidBundle {
		t.Fatalf("code = %q, ok = %v, err = %v", code, ok, err)
	}
}

func TestValidateEnforcesEntryLimit(t *testing.T) {
	data := newBundle(t).bytes()
	limits := DefaultLimits()
	limits.MaxEntries = 2
	_, err := Validate(context.Background(), bytes.NewReader(data),
		int64(len(data)), limits)
	code, ok := ErrorCode(err)
	if !ok || code != CodeArchiveLimits {
		t.Fatalf("code = %q, ok = %v, err = %v", code, ok, err)
	}
}

func TestValidateEnforcesEntrySize(t *testing.T) {
	data := newBundle(t).bytes()
	limits := DefaultLimits()
	limits.MaxEntryBytes = 8
	limits.MaxUncompressedBytes = 1 << 20
	_, err := Validate(context.Background(), bytes.NewReader(data),
		int64(len(data)), limits)
	code, ok := ErrorCode(err)
	if !ok || code != CodeArchiveLimits {
		t.Fatalf("code = %q, ok = %v, err = %v", code, ok, err)
	}
}

func TestValidateToleratesDirectoryEntries(t *testing.T) {
	// A bundle packed by hand may carry directory entries; they hold no
	// bytes and refusing them would make a valid book unreadable.
	data := newBundle(t).dup("source/", "").dup("assets/", "").bytes()
	if _, err := validateBytes(t, data); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateStopsOnCancellation(t *testing.T) {
	data := newBundle(t).bytes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Validate(ctx, bytes.NewReader(data), int64(len(data)),
		DefaultLimits())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestValidateRefusesBadInput(t *testing.T) {
	if _, err := Validate(nil, bytes.NewReader(nil), 0,
		DefaultLimits()); !errors.Is(err, ErrInvalidValidationInput) {
		t.Fatalf("nil context: %v", err)
	}
	if _, err := Validate(context.Background(), nil, 0,
		DefaultLimits()); !errors.Is(err, ErrInvalidValidationInput) {
		t.Fatalf("nil reader: %v", err)
	}
	limits := DefaultLimits()
	limits.MaxEntries = 0
	if _, err := Validate(context.Background(), bytes.NewReader(nil), 0,
		limits); !errors.Is(err, ErrInvalidValidationInput) {
		t.Fatalf("bad limits: %v", err)
	}
}

// TestErrorCodeIsNotATypedNil guards the handler's branch: a non-validation
// error must not look like one.
func TestErrorCodeIsNotATypedNil(t *testing.T) {
	if _, ok := ErrorCode(errors.New("boom")); ok {
		t.Fatal("a plain error reported as a ValidationError")
	}
	if _, ok := ErrorCode(nil); ok {
		t.Fatal("nil reported as a ValidationError")
	}
}

// TestMediaTypeIsNotAZip states the choice a client depends on: a bundle is
// not application/zip, or a client unzips it instead of opening it.
func TestMediaTypeIsNotAZip(t *testing.T) {
	if strings.HasSuffix(MediaType, "/zip") {
		t.Fatalf("media type %q reads as a plain archive", MediaType)
	}
}
