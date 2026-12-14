import { test } from "node:test";
import assert from "node:assert/strict";

// static/i18n.js is a classic script that puts the lookup on
// globalThis, because ui.js is classic and the reader's scripts are
// modules. It reads the catalog out of the page, so these tests install
// a document that answers with one.

async function fresh(catalog) {
  globalThis.document =
    catalog === undefined
      ? undefined
      : { querySelector: () => ({ getAttribute: () => catalog }) };
  globalThis.liseurResetI18n?.();
  await import(`../static/i18n.js?${Math.random()}`);
  globalThis.liseurResetI18n();
}

test("an English page falls back to the key, which is the English text", async () => {
  await fresh(undefined);
  assert.equal(globalThis.liseurT("Save offline"), "Save offline");
  assert.equal(globalThis.liseurT("of %s", 12), "of 12");
});

test("the catalog from the page is what is shown", async () => {
  await fresh(JSON.stringify({ "Save offline": "保存到离线", "of %s": "共 %s" }));
  assert.equal(globalThis.liseurT("Save offline"), "保存到离线");
  assert.equal(globalThis.liseurT("Saved offline"), "Saved offline", "an untranslated key stays English");
});

test("slots are filled in order and %% stays a literal percent", async () => {
  await fresh(
    JSON.stringify({
      "Uploading %s of %s…": "正在上传第 %s 个，共 %s 个…",
      "Uploading… %s%%": "正在上传… %s%%",
    }),
  );
  assert.equal(globalThis.liseurT("Uploading %s of %s…", 2, 5), "正在上传第 2 个，共 5 个…");
  assert.equal(globalThis.liseurT("Uploading… %s%%", 40), "正在上传… 40%");
});

test("a missing argument leaves the slot visible instead of dropping it", async () => {
  await fresh(JSON.stringify({ "of %s": "共 %s" }));
  assert.equal(globalThis.liseurT("of %s"), "共 %s");
});

test("a malformed catalog does not break the page", async () => {
  await fresh("{not json");
  assert.equal(globalThis.liseurT("Save offline"), "Save offline");
});

test("a page with no catalog element at all is English", async () => {
  globalThis.document = { querySelector: () => null };
  globalThis.liseurResetI18n?.();
  await import(`../static/i18n.js?${Math.random()}`);
  globalThis.liseurResetI18n();
  assert.equal(globalThis.liseurT("Save offline"), "Save offline");
});
