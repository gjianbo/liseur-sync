package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chmouel/liseur-sync/internal/store"
)

// The interface language (this is what decides whether a page is drawn
// in English or in Chinese). English is the source and the default, so
// every other test in this package keeps asserting English copy; these
// are the ones that say the alternative works and that choosing it
// sticks.

// getWithCookies is page() with more than one cookie, which is what a
// signed-in browser sending a preference actually looks like.
func getWithCookies(t *testing.T, ts *httptest.Server, path string, cookies ...*http.Cookie) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", ts.URL+path, nil)
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// langCookie is the preference cookie as a browser that chose a
// language would carry it.
func langCookie(l Lang) *http.Cookie {
	return &http.Cookie{Name: prefsCookie, Value: langToken(l), Path: "/"}
}

func TestInterfaceIsEnglishWithoutAChoice(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	code, body := getWithCookies(t, ts, "/ui/library", cookie)
	if code != http.StatusOK {
		t.Fatalf("library: %d", code)
	}
	if !strings.Contains(body, `<html lang="en"`) {
		t.Error("the shell did not declare English")
	}
	if !strings.Contains(body, "Log out") {
		t.Error("the English shell is gone")
	}
}

func TestInterfaceIsChineseWhenTheCookieSaysSo(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	code, body := getWithCookies(t, ts, "/ui/library", cookie, langCookie(langZH))
	if code != http.StatusOK {
		t.Fatalf("library: %d", code)
	}
	if !strings.Contains(body, `<html lang="zh-Hans"`) {
		t.Error("the shell did not declare the chosen language")
	}
	// The rail, the shelf heading and a filter chip: three different
	// templates, so this is not one page's worth of translation.
	for _, want := range []string{"书架", "退出登录", "在读"} {
		if !strings.Contains(body, want) {
			t.Errorf("the Chinese shell is missing %q", want)
		}
	}
	if strings.Contains(body, "Log out") {
		t.Error("the English shell leaked through the chosen language")
	}
}

func TestAcceptLanguagePicksChineseBeforeAChoice(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	req, _ := http.NewRequest("GET", ts.URL+"/ui/library", nil)
	req.AddCookie(cookie)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	body := string(b)
	if !strings.Contains(body, `<html lang="zh-Hans"`) {
		t.Error("a browser asking for Chinese did not get it")
	}
	if !strings.Contains(body, "书架") {
		t.Error("the shelf is still English for a Chinese browser")
	}
}

// The cookie is the decision; the browser's header is only a guess. A
// browser that asks for English but has chosen Chinese gets Chinese.
func TestTheChosenLanguageBeatsAcceptLanguage(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	req, _ := http.NewRequest("GET", ts.URL+"/ui/library", nil)
	req.AddCookie(cookie)
	req.AddCookie(langCookie(langZH))
	req.Header.Set("Accept-Language", "en-GB,en;q=0.9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "书架") {
		t.Error("an English header overrode a chosen language")
	}
}

// Choosing a language goes through the same preference route as the
// theme, and is remembered the same way.
func TestChoosingALanguageIsRememberedInTheCookie(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	_, body := getWithCookies(t, ts, "/ui/settings", cookie)
	csrf := extractCSRF(t, body)

	form := url.Values{"csrf": {csrf}, "lang": {string(langZH)}, "back": {"settings"}}
	req, _ := http.NewRequest("POST", ts.URL+"/ui/preferences", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	resp, err := noRedirect().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("preferences: %d", resp.StatusCode)
	}
	var found bool
	for _, c := range resp.Cookies() {
		if c.Name == prefsCookie && strings.Contains(c.Value, langToken(langZH)) {
			found = true
		}
	}
	if !found {
		t.Errorf("the language was not written into %s: %v", prefsCookie, resp.Cookies())
	}
}

// A chosen language has to be something the reader can undo. Choosing
// "follow the browser" again drops the token, so the header decides
// from then on.
func TestChoosingTheBrowserAgainClearsTheChoice(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	_, body := getWithCookies(t, ts, "/ui/settings", cookie, langCookie(langZH))
	csrf := extractCSRF(t, body)

	form := url.Values{"csrf": {csrf}, "lang": {langAuto}, "back": {"settings"}}
	req, _ := http.NewRequest("POST", ts.URL+"/ui/preferences", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	req.AddCookie(langCookie(langZH))
	resp, err := noRedirect().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("preferences: %d", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == prefsCookie && strings.Contains(c.Value, langTokenPrefix) {
			t.Errorf("the language token survived: %s", c.Value)
		}
	}
}

// An unknown token is user input, not a language: it must not clear the
// theme or break the page.
func TestAnUnknownLanguageTokenFallsBackToTheBrowser(t *testing.T) {
	ts, _ := testServer(t)
	cookie := loginCookie(t, ts)
	for _, token := range []string{"lang-klingon", "lang-"} {
		code, body := getWithCookies(t, ts, "/ui/library", cookie,
			&http.Cookie{Name: prefsCookie, Value: "dark.grid." + token, Path: "/"})
		if code != http.StatusOK {
			t.Fatalf("%s: %d", token, code)
		}
		if !strings.Contains(body, `<html lang="en"`) {
			t.Errorf("%s: an unknown token chose a language", token)
		}
		if !strings.Contains(body, `data-theme="dark"`) {
			t.Errorf("%s: an unknown token dropped the theme", token)
		}
	}
}

// A catalog entry with no Chinese is a line somebody meant to translate
// and did not, and it would show as English in the middle of a Chinese
// page. The empty string is the giveaway.
func TestNoChineseMessageIsEmpty(t *testing.T) {
	for src, zh := range zhMessages {
		if strings.TrimSpace(zh) == "" {
			t.Errorf("empty translation for %q", src)
		}
		if src == zh {
			t.Errorf("%q is translated to itself", src)
		}
	}
	for noun, zh := range zhNouns {
		if strings.TrimSpace(zh) == "" {
			t.Errorf("empty noun for %q", noun)
		}
	}
}

// A translation has to keep the format verbs of the English it replaces:
// T() formats the translated string, so a dropped verb turns into
// "%!s(MISSING)" on the page and an extra one into "%!(EXTRA ...)".
// Nothing else checks this — go vet cannot see through T().
func TestTranslationsKeepTheirFormatVerbs(t *testing.T) {
	verbs := regexp.MustCompile(`%[-+# 0-9.*\[\]]*[a-zA-Z%]`)
	for src, zh := range zhMessages {
		got := verbs.FindAllString(zh, -1)
		want := verbs.FindAllString(src, -1)
		if len(got) != len(want) {
			t.Errorf("%q has %v in Chinese but %v in English", src, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%q uses %q where the English has %q", src, got[i], want[i])
			}
		}
	}
}

// Chinese does not inflect a counted noun, so Plural must not add an "s"
// to the one noun it knows and must not lose the number it was given.
func TestChinesePluralDoesNotInflect(t *testing.T) {
	if got := langZH.Plural(3, "book"); got != "3 本书" {
		t.Errorf("Plural(3, book) = %q", got)
	}
	if got := langZH.Plural(1, "book"); got != "1 本书" {
		t.Errorf("Plural(1, book) = %q", got)
	}
	// A noun with no entry falls back to the English form rather than
	// dropping the number or printing a marker.
	if got := langZH.Plural(2, "widget"); got != "2 widgets" {
		t.Errorf("Plural(2, widget) = %q", got)
	}
}

// The date layouts a page asks for must actually format the language
// they are picked for: a Chinese page that still prints "Dec 14" is the
// bug this whole file exists to avoid.
func TestDateLayoutsFollowTheLanguage(t *testing.T) {
	moment := time.Date(2026, 12, 4, 9, 5, 0, 0, time.UTC)
	cases := []struct {
		name  string
		zh    string
		en    string
		gotZH string
		gotEN string
	}{
		{"date", "2026-12-04", "Dec 4, 2026", moment.Format(dateFormat(langZH)), moment.Format(dateFormat(langEN))},
		{"long", "2026-12-04", "4 Dec 2026", moment.Format(dateFormatLong(langZH)), moment.Format(dateFormatLong(langEN))},
		{"short", "12月04日", "Dec 4", moment.Format(dateFormatShort(langZH)), moment.Format(dateFormatShort(langEN))},
		{"time", "12-04 09:05", "Dec 4 09:05", moment.Format(dateFormatTime(langZH)), moment.Format(dateFormatTime(langEN))},
	}
	for _, c := range cases {
		if c.gotZH != c.zh {
			t.Errorf("%s in Chinese = %q want %q", c.name, c.gotZH, c.zh)
		}
		if c.gotEN != c.en {
			t.Errorf("%s in English = %q want %q", c.name, c.gotEN, c.en)
		}
	}
}

// The scan notice is assembled rather than looked up, so it is the one
// place a translated frame can end up wrapped around an English clause
// (or the other way round). This pins the whole sentence.
func TestScanNoticeIsAllChinese(t *testing.T) {
	quiet := langZH.T("Catalog is up to date.")
	if got := scanNotice(langZH, store.ReconcileResult{}, quiet); got != "扫描完成。目录已是最新。" {
		t.Errorf("an unchanged pass said %q", got)
	}
	got := scanNotice(langZH, store.ReconcileResult{Added: 3, Missing: 1}, "")
	if got != "扫描完成：新增 3、缺失 1。" {
		t.Errorf("a changed pass said %q", got)
	}
	if strings.ContainsAny(got, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		t.Errorf("a Chinese notice carries English: %q", got)
	}
}
