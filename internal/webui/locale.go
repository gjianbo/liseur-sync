package webui

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/text/language"
)

// Interface languages.
//
// English is the source language: every string in the templates is
// written in it, and it doubles as the lookup key in the message
// catalog. A missing translation therefore renders the English text
// rather than a marker or an empty element, which is what makes an
// upstream change to a sentence safe to merge — it shows in English
// until somebody translates it again.
//
// The tag is also what goes into <html lang> and what the preference
// cookie stores, so there is one spelling of a language everywhere.
type Lang string

const (
	langEN Lang = "en"
	langZH Lang = "zh-Hans"
)

// langTokenPrefix is how a language is written into the preference
// cookie, next to the theme and the view mode. A cookie written before
// languages existed carries no such token and falls through to the
// browser's own preference, like any other missing token.
const langTokenPrefix = "lang-"

// langAuto is what the settings page posts to stop choosing: the
// browser's own preference decides again. It is a form value, never a
// cookie token, because "no token" is how the cookie already says it.
const langAuto = "auto"

// langs is what the settings page offers, in the order it offers them.
var langs = []Lang{langEN, langZH}

// parseLangToken reads one cookie token, and says whether it named a
// language this build knows.
func parseLangToken(token string) (Lang, bool) {
	for _, l := range langs {
		if token == langTokenPrefix+string(l) {
			return l, true
		}
	}
	return "", false
}

func langToken(l Lang) string { return langTokenPrefix + string(l) }

// langMatcher resolves an Accept-Language header. English is the
// default and Simplified Chinese the only alternative, so the order of
// this list is the whole policy.
var langMatcher = language.NewMatcher([]language.Tag{
	language.English,
	language.SimplifiedChinese,
})

// chineseBase is "zh" without a script, which is what a matcher over
// those two tags narrows any Chinese request to: zh-CN, zh-TW, zh-Hant
// and plain zh all arrive here.
var chineseBase = language.MustParseBase("zh")

// langFromAcceptLanguage picks a language for a browser that has not
// chosen one. An absent or unparseable header is English.
//
// It asks the matcher for a tag rather than for an index into the table
// above, so adding a language to langs cannot silently read the wrong
// entry. A reader whose browser asks for Traditional Chinese gets the
// Simplified catalog: it is the only Chinese translation that exists,
// and Simplified is closer to what they asked for than English is.
func langFromAcceptLanguage(header string) Lang {
	if header == "" {
		return langEN
	}
	tag, _ := language.MatchStrings(langMatcher, header)
	if base, _ := tag.Base(); base == chineseBase {
		return langZH
	}
	return langEN
}

// langOf is the language one request should be answered in: the cookie
// when the reader has picked one there, the browser's preference
// otherwise. Nothing is remembered here — an automatically detected
// language stays automatic until somebody chooses one on the settings
// page, so a machine that later switches to Chinese starts answering
// in Chinese instead of being pinned by an old guess.
func langOf(r *http.Request) Lang {
	if l := readPrefs(r).Lang; l != "" {
		return l
	}
	return langFromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// T translates an English source string for this language. The source
// string is the key; an untranslated one comes back unchanged. Format
// verbs are shared with the English text, so arguments are the same in
// both languages.
func (l Lang) T(src string, args ...any) string {
	msg := src
	if l == langZH {
		if translated, ok := zhMessages[src]; ok {
			msg = translated
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// Plural counts things in words. English inflects the noun, Chinese
// does not, so the Chinese shelf is "3 本书" where English is "3
// books"; a noun with no entry falls back to the English form rather
// than to "@@".
func (l Lang) Plural(n int, noun string) string {
	if l == langZH {
		if zh, ok := zhNouns[noun]; ok {
			return strconv.Itoa(n) + " " + zh
		}
	}
	return plural(n, noun)
}

// placeholder is orPlaceholder in the page's language.
func (l Lang) placeholder(s string) string {
	if s == "" {
		return l.T("(untitled)")
	}
	return s
}

// credit names a book's authors in one line, the way credit does, in
// the page's language: Chinese separates names with "、" and counts the
// rest with "等 N 人" rather than "and N others".
func (l Lang) credit(names []string) string {
	const shown = 3
	if l != langZH {
		return credit(names)
	}
	if len(names) <= shown {
		return strings.Join(names, "、")
	}
	return strings.Join(names[:shown], "、") + " 等 " + strconv.Itoa(len(names)) + " 人"
}

// sep is what separates items in a list that a sentence joins itself:
// a comma in English, the enumeration comma in Chinese.
func (l Lang) sep() string {
	if l == langZH {
		return "、"
	}
	return ", "
}

// list joins names the way the language joins a list: English with
// commas and a final "and", Chinese with "、" and a final "和".
func (l Lang) list(items []string) string {
	if l != langZH {
		return joinWithAnd(items)
	}
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + "和" + items[1]
	}
	return strings.Join(items[:len(items)-1], "、") + "和" + items[len(items)-1]
}

// byline joins a book's authors the way a byline is punctuated, which
// is not how a sentence lists things: English separates them with a
// comma, never with "and", and Chinese uses the enumeration comma.
func (l Lang) byline(names []string) string {
	if l == langZH {
		return strings.Join(names, "、")
	}
	return strings.Join(names, ", ")
}

// dateFormat is how a date is written in the page's language: the
// English three-letter month, or the year-first form Chinese reads
// without guessing which number is the day.
func dateFormat(l Lang) string {
	if l == langZH {
		return "2006-01-02"
	}
	return "Jan 2, 2006"
}

// dateFormatLong is the day-first spelling some lists use.
func dateFormatLong(l Lang) string {
	if l == langZH {
		return "2006-01-02"
	}
	return "2 Jan 2006"
}

// dateFormatShort is the month and day under a card, where the year is
// noise: a shelf is about what was read lately.
func dateFormatShort(l Lang) string {
	if l == langZH {
		return "01月02日"
	}
	return "Jan 2"
}

// dateFormatTime is a moment: a day and a time of day.
func dateFormatTime(l Lang) string {
	if l == langZH {
		return "01-02 15:04"
	}
	return "Jan 2 15:04"
}

// langName is what the settings page calls a language. It is written in
// the language itself, the way a language picker is expected to read,
// rather than translated into the current one.
func langName(l Lang) string {
	switch l {
	case langZH:
		return "简体中文"
	default:
		return "English"
	}
}

// themeName is how a theme is named inside a sentence. The two palettes
// with proper names keep them; the three that describe a preference are
// translated.
func themeName(l Lang, theme string) string {
	switch theme {
	case themeDark:
		return l.T("dark")
	case themeLight:
		return l.T("light")
	case themeSystem:
		return l.T("system")
	case themeTokyoNight:
		return "Tokyo Night"
	case themeRosePine:
		return "Rosé Pine"
	}
	return theme
}

// Error translates a message that came from the server rather than from
// a template: a refusal, a validation failure, a constant in the admin
// package. It tries the catalog first and then the handful of
// messages that carry a number, because those cannot be keys: the
// English text has the count baked in by the time it reaches a page.
func (l Lang) Error(msg string) string {
	if l != langZH || msg == "" {
		return msg
	}
	if translated, ok := zhMessages[msg]; ok {
		return translated
	}
	if n, ok := countIn(msg, "password must be at least ", " characters"); ok {
		return "密码至少需要 " + n + " 个字符"
	}
	if n, ok := countIn(msg, "a user name may be at most ", " characters"); ok {
		return "用户名最多 " + n + " 个字符"
	}
	return msg
}

// countIn pulls the number out of a message shaped prefix+N+suffix, and
// says whether it was shaped that way at all.
func countIn(msg, prefix, suffix string) (string, bool) {
	rest, ok := strings.CutPrefix(msg, prefix)
	if !ok {
		return "", false
	}
	n, ok := strings.CutSuffix(rest, suffix)
	if !ok {
		return "", false
	}
	if _, err := strconv.Atoi(n); err != nil {
		return "", false
	}
	return n, true
}

// readerPromptPlaceholderList is the list of placeholders under the
// prompt field, joined the way the language joins a list. The tokens
// themselves are not translated: they are what the reader types.
func readerPromptPlaceholderList(l Lang) string {
	if l == langZH {
		return "{title}、{author}、{series}、{chapter}、{page}、{pages}、{percent} 和 {text}。"
	}
	return readerPromptPlaceholders + "."
}
