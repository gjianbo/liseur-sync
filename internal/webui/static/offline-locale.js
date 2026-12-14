// Cached shelf and reader documents come in both languages. Select the
// variant here, where the current preference cookie is available even
// without a network connection. The server handles uncontrolled pages.
(function () {
  if (!navigator.serviceWorker?.controller) return;

  const prefs = document.cookie.split(";").map(cookie => cookie.trim())
    .find(cookie => cookie.startsWith("liseur_ui="))?.slice("liseur_ui=".length);
  const chosen = prefs?.split(".").find(token => token === "lang-en" || token === "lang-zh-Hans");
  const browser = (navigator.languages || [navigator.language]).find(tag => /^(en|zh)(-|$)/i.test(tag));
  const lang = chosen?.slice("lang-".length) || (/^zh(-|$)/i.test(browser) ? "zh-Hans" : "en");
  if (document.documentElement.lang === lang) return;

  const url = new URL(location.href);
  // A partial cache can answer with the other language. Try once.
  if (url.searchParams.get("lang") === lang) return;
  url.searchParams.set("lang", lang);
  location.replace(url.href);
})();
