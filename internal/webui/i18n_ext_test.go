package webui_test

import "testing"

// The catalog lookup the scripts use: static/i18n.js, which reads the
// JSON the server puts in the page and falls back to the English key.
func TestScriptsTranslateFromThePageCatalog(t *testing.T) {
	runNodeTests(t, "i18n.test.mjs")
}
