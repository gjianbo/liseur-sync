import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";
import { webcrypto } from "node:crypto";

const asset = (name) => new URL(`../static/offline/${name}`, import.meta.url);

test("offline manifest is stable and scoped", async () => {
  const manifest = JSON.parse(await readFile(asset("manifest.json"), "utf8"));
  assert.equal(manifest.id, undefined);
  assert.equal(manifest.start_url, "./");
  assert.equal(manifest.scope, "./");
  assert.equal(manifest.display, "standalone");
  assert.deepEqual(manifest.icons.map((icon) => icon.src), [
    "./icon.svg", "./icon-512.svg", "./icon-192.png", "./icon-512.png", "./icon-maskable-512.png",
  ]);
});

test("offline app identities inherit deployment-specific start URLs", async () => {
  const manifest = JSON.parse(await readFile(asset("manifest.json"), "utf8"));
  const identities = ["a", "b"].map(prefix => {
    const start = new URL(manifest.start_url, `https://reader.example/${prefix}/ui/offline/manifest.json`);
    return manifest.id === undefined ? start.href : new URL(manifest.id, start.origin).href;
  });
  assert.deepEqual(identities, ["https://reader.example/a/ui/offline/", "https://reader.example/b/ui/offline/"]);
});

test("offline worker names only the shell assets", async () => {
  const worker = await readFile(asset("sw.js"), "utf8");
  for (const name of ["./shell.html", "./manifest.json", "./offline.css", "./offline.js", "./offline-shelf.js", "./icon.svg", "./icon-512.svg", "./apple-touch-icon.png"]) {
    assert.match(worker, new RegExp(name.replace(".", "\\.")));
  }
  for (const forbidden of ["/v1/", "Authorization", "token", "book"]) {
    assert.doesNotMatch(worker.toLowerCase(), new RegExp(forbidden.toLowerCase()));
  }
  for (const asset of ["./read/", "./assets/offline-account.js", "./assets/offline-storage.js", "./assets/offline-sync.js", "./assets/reader-app.js", "./assets/vendor/readium/readium.js"]) {
    assert.match(worker, new RegExp(asset.replaceAll(".", "\\.")));
  }
  assert.doesNotMatch(worker, /cache\.put/);
});

test("offline shell contains no personalized placeholders", async () => {
  const shell = await readFile(asset("shell.html"), "utf8");
  assert.doesNotMatch(shell, /alice|csrf|token|api|book id/i);
  assert.match(shell, /Offline shelf/);
  assert.match(shell, /offline\.js/);
  assert.match(shell, /offline-shelf\.js/);
  assert.match(shell, /\.\.\/library/);
});

async function workerHarness({ fetch: network = async () => { throw new Error("offline"); }, batchFails = false } = {}) {
  const root = "/sync/ui/offline/";
  const revision = "new";
  const listeners = new Map();
  const stores = new Map();
  const deleted = [];
  const prefix = "liseur-sync-offline-shell-" + encodeURIComponent(root) + "-";
  const current = prefix + revision;
  let installation = [];
  let claimed = false;
  const individuallyAdded = [];
  const cacheFor = name => {
    if (!stores.has(name)) stores.set(name, new Map());
    return {
      match: async request => stores.get(name).get(request.url || request)?.clone(),
      addAll: async requests => {
        installation = requests;
        if (batchFails) throw new Error("an asset is unreachable");
      },
      add: async request => {
        individuallyAdded.push(request);
        if (request.url.endsWith("shell.html?lang=zh-Hans")) throw new Error("Chinese shelf unavailable");
        stores.get(name).set(request.url, new Response("cached"));
      },
    };
  };
  runInNewContext((await readFile(asset("sw.js"), "utf8"))
    .replaceAll("__OFFLINE_SHELL_REVISION__", revision), {
    self: {
      location: new URL("https://reader.example" + root + "sw.js"),
      addEventListener: (name, handler) => listeners.set(name, handler),
      clients: { claim: async () => { claimed = true; } },
    },
    caches: {
      open: async name => cacheFor(name),
      keys: async () => [...stores.keys()],
      delete: async name => { deleted.push(name); return stores.delete(name); },
    },
    URL, Request, Response, Headers, crypto: webcrypto, Uint8Array, btoa,
    fetch: network,
  });
  return {
    stores, deleted, prefix, current, individuallyAdded,
    get installation() { return installation; },
    get claimed() { return claimed; },
    put(name, path, response) {
      cacheFor(name);
      stores.get(name).set("https://reader.example" + path, response);
    },
    async lifecycle(name) {
      let promise;
      listeners.get(name)({ waitUntil: value => { promise = value; } });
      await promise;
    },
    fetch(path, mode = "navigate", method = "GET") {
      let promise;
      listeners.get("fetch")({
        request: { url: "https://reader.example" + path, mode, method },
        respondWith: value => { promise = value; },
      });
      return promise;
    },
  };
}

test("worker installs fresh assets without forcing an active reader to upgrade", async () => {
  const worker = await workerHarness();
  await worker.lifecycle("install");
  assert.ok(worker.installation.length > 20);
  for (const request of worker.installation) {
    assert.equal(request.cache, "reload");
    assert.ok(new URL(request.url).pathname.startsWith("/sync/ui/offline/"));
  }
  for (const path of ["shell.html", "read/"]) {
    for (const lang of ["en", "zh-Hans"]) {
      assert(worker.installation.some(req => req.url.endsWith(path + "?lang=" + lang)));
    }
  }
  assert.equal(worker.claimed, false);
});

test("a failed batch install keeps the assets that can be cached", async () => {
  const worker = await workerHarness({ batchFails: true });
  await worker.lifecycle("install");
  assert.equal(worker.individuallyAdded.length, worker.installation.length);
  const paths = [...worker.stores.get(worker.current).keys()];
  assert(paths.some(path => path.endsWith("/shell.html?lang=en")));
  assert(!paths.some(path => path.endsWith("/shell.html?lang=zh-Hans")));
  assert(paths.some(path => path.endsWith("/read/?lang=zh-Hans")));
});

test("a missing language consults the server before returning an offline fallback", async () => {
  const base = "/sync/ui/offline/";
  let reachable = true;
  const attempts = [];
  const worker = await workerHarness({ fetch: async request => {
    attempts.push(new URL(request.url).searchParams.get("lang"));
    if (!reachable) throw new Error("offline");
    return new Response("简体中文");
  } });
  worker.put(worker.current, base + "shell.html?lang=en", new Response("English"));
  assert.equal(await (await worker.fetch(base)).text(), "English");
  assert.deepEqual(attempts, [], "a normal cached navigation makes no network request");
  assert.equal(await (await worker.fetch(base + "?lang=zh-Hans")).text(), "简体中文");
  assert.deepEqual(attempts, ["zh-Hans"]);
  reachable = false;
  assert.equal(await (await worker.fetch(base + "?lang=zh-Hans")).text(), "English");
});

test("worker activation cleans only older generations of its deployment", async () => {
  const worker = await workerHarness();
  worker.put(worker.prefix + "old", "/sync/ui/offline/shell.html", new Response("old"));
  worker.put(worker.current, "/sync/ui/offline/shell.html", new Response("new"));
  worker.put("liseur-sync-offline-shell-%2Fother%2Fui%2Foffline%2F-old", "/other/ui/offline/shell.html", new Response("other"));
  await worker.lifecycle("activate");
  assert.deepEqual(worker.deleted, [worker.prefix + "old"]);
  assert.equal(worker.claimed, true);
  assert.equal(worker.stores.size, 2);
});

test("worker serves reader and modules from the same generation with fresh CSP nonces", async () => {
  const worker = await workerHarness();
  const path = "/sync/ui/offline/read/";
  const response = new Response('<script type="module" nonce="original" src="../assets/reader-app.js"></script>', {
    headers: {
      "Content-Security-Policy": "default-src 'none'; script-src 'nonce-original' 'strict-dynamic'",
      "Content-Type": "text/html",
      "Content-Length": "123",
    },
  });
  worker.put(worker.current, path + "?lang=en", response);
  worker.put(worker.prefix + "old", "/sync/ui/offline/assets/reader-app.js", new Response("old"));
  worker.put(worker.current, "/sync/ui/offline/assets/reader-app.js", new Response("current"));
  const first = await worker.fetch(path + "?book=one");
  const second = await worker.fetch(path + "?book=two");
  const nonce = first.headers.get("Content-Security-Policy").match(/'nonce-([^']+)'/)[1];
  assert.notEqual(nonce, "original");
  assert.match(await first.text(), new RegExp(`nonce="${nonce.replace(/[+]/g, "\\+")}"`));
  assert.notEqual(first.headers.get("Content-Security-Policy"), second.headers.get("Content-Security-Policy"));
  assert.equal(first.headers.get("Content-Length"), null);
  assert.equal(await (await worker.fetch("/sync/ui/offline/assets/reader-app.js", "cors")).text(), "current");
});

test("worker selects the language without varying the reader by its book query", async () => {
  const worker = await workerHarness();
  const base = "/sync/ui/offline/";
  worker.put(worker.current, base + "shell.html?lang=en", new Response("English"));
  worker.put(worker.current, base + "shell.html?lang=zh-Hans", new Response("简体中文"));
  worker.put(worker.current, base + "read/?lang=zh-Hans", new Response('<html lang="zh-Hans">', {
    headers: { "Content-Security-Policy": "script-src 'nonce-original'" },
  }));
  assert.equal(await (await worker.fetch(base)).text(), "English");
  assert.equal(await (await worker.fetch(base + "?lang=zh-Hans")).text(), "简体中文");
  assert.match(await (await worker.fetch(base + "read/?book=one&lang=zh-Hans")).text(), /<html lang="zh-Hans">/);
  assert.match(await (await worker.fetch(base + "read/")).text(), /<html lang="zh-Hans">/,
    "a partial install can still serve the other language");
});

test("a controlled document follows the latest choice and keeps its reader URL", async () => {
  const source = await readFile(new URL("../static/offline-locale.js", import.meta.url), "utf8");
  const choose = (cookie, languages, pageLang, url, controller = {}) => {
    let replacement;
    runInNewContext(source, {
      URL,
      navigator: { languages, serviceWorker: { controller } },
      document: { cookie, documentElement: { lang: pageLang } },
      location: { href: "https://reader.example/sync/ui/offline/" + url,
        replace: next => { replacement = new URL(next); } },
    });
    return replacement;
  };
  const zh = choose("liseur_ui=dark.grid.lang-zh-Hans", ["en-GB"], "en", "read/?book=a#place");
  assert.equal(zh.searchParams.get("lang"), "zh-Hans");
  assert.equal(zh.searchParams.get("book"), "a");
  assert.equal(zh.hash, "#place");
  assert.equal(choose("liseur_ui=lang-en", ["zh-TW"], "zh-Hans", "?lang=zh-Hans").search, "?lang=en");
  assert.equal(choose("liseur_ui=dark", ["fr", "zh-TW", "en"], "en", "").search, "?lang=zh-Hans");
  assert.equal(choose("liseur_ui=lang-zh-Hans", ["en"], "en", "?lang=zh-Hans"), undefined,
    "a partial cache must not send the page into a reload loop");
  assert.equal(choose("liseur_ui=lang-zh-Hans", ["en"], "en", "", null), undefined,
    "an uncontrolled page accepts the server's language");
});

test("worker leaves API, account bootstrap, unrelated navigation and mutations alone", async () => {
  const worker = await workerHarness();
  for (const path of ["/sync/v1/ops", "/sync/ui/offline/account", "/sync/ui/login", "/other/ui/offline/"]) {
    assert.equal(worker.fetch(path), undefined);
  }
  assert.equal(worker.fetch("/sync/ui/offline/shell.html", "cors", "POST"), undefined);
  const response = await worker.fetch("/sync/ui/offline/");
  assert.equal(response.type, "error");
});
