// Translation for the scripts that run in a page.
//
// A classic script on purpose: ui.js is one too, and the reader's
// scripts are modules, so neither can import the other's exports. Both
// read `globalThis.liseurT` instead, and the node tests that import a
// module with no page get the fallback below, which answers with the
// English key.
//
// The catalog is not a script and not a bundle: it is a JSON object in
// a data attribute of the page (the reader's #reader-config, or the
// body of a UI page), written by the server. That keeps the CSP as it
// is — no inline code, nothing to nonce beyond the tag itself — and a
// page that needs no translation carries no catalog at all.
//
// The key is the English text, the same convention the Go side uses, so
// an untranslated string renders in English rather than as a marker.
(function () {
  let catalog = null;

  function load() {
    if (catalog) return catalog;
    catalog = {};
    if (typeof document === "undefined") return catalog;
    const el = document.querySelector("[data-i18n]");
    if (!el) return catalog;
    try {
      const raw = el.getAttribute("data-i18n");
      catalog = raw ? JSON.parse(raw) : {};
    } catch {
      // A malformed catalog must not break the page: English is a
      // perfectly good answer, and it is what the key already is.
      catalog = {};
    }
    return catalog;
  }

  // liseurT looks up an English string and fills its %s / %d slots, in
  // order.
  globalThis.liseurT = function (key, ...args) {
    const message = load()[key] ?? key;
    let i = 0;
    // %% is a literal percent, as it is in Go's Sprintf: a progress
    // figure writes "Uploading… %s%%" once for both languages.
    return message.replace(/%%|%[sd]/g, (match) => {
      if (match === "%%") return "%";
      return i < args.length ? String(args[i++]) : match;
    });
  };

  // liseurResetI18n is for tests that replace the document between
  // cases.
  globalThis.liseurResetI18n = function () {
    catalog = null;
  };
})();
