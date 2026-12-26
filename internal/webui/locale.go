package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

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

// langFromURL is used only for pre-rendered offline variants and for the
// handoff to a reader hostname that does not receive the UI preference cookie.
func langFromURL(r *http.Request) Lang {
	tag := r.URL.Query().Get("lang")
	for _, l := range langs {
		if tag == string(l) {
			return l
		}
	}
	return langOf(r)
}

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

// localeDates is everything a page needs to spell a date or a chart
// tick. Go's time layouts carry no locale of their own, so a language
// owns its layouts and weekday captions here. Adding one means a case
// in this table and a new locale_xx.go message file — no page and no
// chart should have to ask which language it is drawing.
type localeDates struct {
	Date, Long, Short, Time string
	Month, MonthYear        string
	Weekdays                [7]string
}

func datesFor(l Lang) localeDates {
	switch l {
	case langZH:
		return localeDates{
			Date: "2006-01-02", Long: "2006-01-02",
			Short: "01月02日", Time: "01-02 15:04",
			Month: "1月", MonthYear: "2006年1月",
			Weekdays: [7]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"},
		}
	default:
		return localeDates{
			Date: "Jan 2, 2006", Long: "2 Jan 2006",
			Short: "Jan 2", Time: "Jan 2 15:04",
			Month: "Jan", MonthYear: "January 2006",
			Weekdays: [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
		}
	}
}

// dateFormat is how a date is written in the page's language: the
// English three-letter month, or the year-first form Chinese reads
// without guessing which number is the day.
func dateFormat(l Lang) string { return datesFor(l).Date }

// dateFormatLong is the day-first spelling some lists use.
func dateFormatLong(l Lang) string { return datesFor(l).Long }

// dateFormatShort is the month and day under a card, where the year is
// noise: a shelf is about what was read lately.
func dateFormatShort(l Lang) string { return datesFor(l).Short }

// dateFormatTime is a moment: a day and a time of day.
func dateFormatTime(l Lang) string { return datesFor(l).Time }

// monthCaption, monthYearCaption and weekdayCaption name a chart tick
// in the page's language. They read the same table as the date layouts
// above, so the chart never needs to know which language it is in.
func monthCaption(l Lang, d time.Time) string { return d.Format(datesFor(l).Month) }

func monthYearCaption(l Lang, d time.Time) string {
	return d.Format(datesFor(l).MonthYear)
}

func weekdayCaption(l Lang, d time.Time) string {
	return datesFor(l).Weekdays[int(d.Weekday())]
}

// nextLang is the other language the top-bar switch offers. The
// three-way choice, including following the browser, stays in Settings.
func nextLang(l Lang) Lang {
	if l == langZH {
		return langEN
	}
	return langZH
}

// langToggleGlyph is a language marker, not a translated word: readers
// of either language recognise the other one's single-character name.
func langToggleGlyph(l Lang) string {
	if l == langZH {
		return "EN"
	}
	return "中"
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

// jsKeys are the strings the browser-side scripts write into the page.
//
// They travel as a JSON object in a data attribute rather than as a
// script: an attribute is decoded by the browser without a CSP
// exception, the payload cannot execute, and a script that needs no
// translation sends nothing. The list is maintained by hand next to
// the translations, which is why a test checks every key against the
// catalog.
var jsKeys = []string{
	" · pending",
	"\"%s\" could not be opened. Try again.",
	"%s books are",
	"%s books selected",
	"%s books.",
	"%s days ago",
	"%s hours ago",
	"%s hr",
	"%s hrs",
	"%s left in book",
	"%s left in chapter",
	"%s min",
	"%s mins",
	"%s minutes ago",
	"%s months ago",
	"%s of %s",
	"%s offline change(s) waiting to sync.",
	"%s page left in chapter",
	"%s pages left in chapter",
	"%s reading changes could not be saved.",
	"%s reading progress",
	"%s will be freed.",
	"%s years ago",
	"%s · %s",
	"%s%% read",
	"%s. %s",
	"1 book selected",
	"1 book.",
	"A %s could not be saved.",
	"A %s could not be saved: %s.",
	"A bookmark cannot have a note.",
	"A finalized session cannot be changed.",
	"A note requires a body.",
	"A publication download needs an account and book.",
	"A publication resource could not be downloaded.",
	"A publication resource could not be loaded.",
	"A publication resource was truncated.",
	"A queued position cannot change its payload.",
	"A reading position needs an account, book and operation.",
	"A reading session could not be saved; other reading will still sync.",
	"A reading status act needs an account, book and operation.",
	"Added",
	"An offline annotation is incomplete.",
	"An offline session checkpoint is incomplete.",
	"An offline session payload is incomplete.",
	"Another device",
	"Audiobook",
	"Bookmark",
	"Books available offline",
	"Both devices are in the same place. Nothing to do.",
	"Cancel",
	"Cancel download",
	"Cancelling…",
	"Chapter %s of %s",
	"Checking the file and pairing it with this book…",
	"Choose one of the available highlight colors.",
	"Close",
	"Continue from %s read on another device?",
	"Continue from the position read on another device?",
	"Continue there",
	"Copied",
	"Copied to the clipboard.",
	"Copy failed",
	"Could not copy.",
	"Could not load the audiobook. Tap the headphones to retry.",
	"Could not open offline storage.",
	"Could not queue a reading status act.",
	"Could not refresh.",
	"Couldn't remove that. Try again.",
	"Delete",
	"Delete this annotation?",
	"Done",
	"Download cancelled",
	"Downloading %s of %s…",
	"Duplicate",
	"Ebook",
	"Edit",
	"Edit attached note:",
	"Edit note:",
	"Exit full screen (f)",
	"Expand audiobook player",
	"Expand player",
	"Failed",
	"Finished",
	"Finished! Added %s books.",
	"Finished! Added 1 book.",
	"Follow audio",
	"Following audio",
	"Full screen (f)",
	"Full screen is unavailable. Add Liseur to your Home Screen for a full-screen reader.",
	"Furthest known on this device; server history has not been verified.",
	"Furthest position forgotten.",
	"Furthest positions are only kept until this tab closes; device storage is unavailable.",
	"Go to %s",
	"Go to page",
	"Go to percentage",
	"Go to the other position",
	"Here",
	"Highlight",
	"Highlight color (yellow, green, blue, pink, purple or orange):",
	"Includes retained server history.",
	"IndexedDB request failed.",
	"IndexedDB transaction failed.",
	"IndexedDB transaction was aborted.",
	"Invalid publication manifest.",
	"Invalid reading position.",
	"Keep",
	"Last page in chapter",
	"Less than a minute",
	"Loading %s%%…",
	"Loading %s…",
	"Loading beginning…",
	"Loading chapter…",
	"Loading end…",
	"Loading next chapter…",
	"Loading page %s…",
	"Loading page…",
	"Loading previous chapter…",
	"Loading saved books…",
	"Mark unread and reset your synced reading position?",
	"Matching speech…",
	"Minimize audiobook player",
	"Minimize player",
	"Near page %s of %s",
	"Network error",
	"No books saved yet. Save a book from its page and it will be here offline.",
	"No other device has a position for this book yet. This page is being sent, and will be there when one asks.",
	"Not known yet",
	"Note",
	"Note about this place in the book:",
	"Note for this passage:",
	"Nothing has been read in this book yet, here or anywhere else. Your place will sync as soon as you have one.",
	"Offline access ended. Close this reader and sign in again.",
	"Offline changes are waiting to sync.",
	"Offline data could not be cleared. Please try signing out again.",
	"Offline download failed",
	"Offline reading is unavailable in this browser.",
	"Offline reading requires a secure browser connection.",
	"Offline shelf",
	"Offline storage is unavailable in this browser.",
	"Offline storage is unavailable.",
	"Offline synchronization stopped.",
	"Offline. Your reading syncs when this device is back online.",
	"One book is",
	"Only your other device has read this book so far.",
	"Open library",
	"Open the offline shelf",
	"Opening the publication…",
	"Page %s of %s",
	"Page number",
	"Pause audiobook",
	"Percentage",
	"Play audiobook",
	"Player docked to %s",
	"Player moved",
	"Position opened. Use Sync to return to your previous place.",
	"Position sync is paused until the reader can measure this page.",
	"Preparing offline copy…",
	"Prompt copied.",
	"Publication positions could not be loaded.",
	"Queued positions could not be updated.",
	"Reading changes are waiting to sync.",
	"Reading changes on this device are waiting to sync. Signing out will remove them. Continue?",
	"Reading history cannot be saved on this device: %s",
	"Reading history could not be loaded.",
	"Reading history could not be saved.",
	"Reading state could not be refreshed.",
	"Ready",
	"Refreshed.",
	"Refreshed. Offline changes are still waiting.",
	"Rejected by server",
	"Remove",
	"Remove from this device?",
	"Remove offline copy",
	"Remove “%s” from this device",
	"Remove “%s” from this device, %s saved",
	"Remove “%s” from this device?",
	"Removed from this device",
	"Resumed where you left off, at %s.",
	"Retry sync",
	"Save offline",
	"Saved %s",
	"Saved offline",
	"Saved on this device",
	"Scanning. This can take a minute.",
	"Send a book",
	"Sending. A large book can take a moment.",
	"Session identity hashing is unavailable.",
	"Sign in again to sync offline changes.",
	"Sign in as the account that saved these books.",
	"Sign in on the original account and device to sync offline changes.",
	"Sign in online to manage downloaded books.",
	"Some offline changes could not be synced.",
	"Speech matched",
	"Stay at %s",
	"Stay here",
	"Synced",
	"Syncing to reading position…",
	"That change could not be made (the server answered %s). Nothing on this page changed — please try again.",
	"That change could not be made. Nothing on this page changed — please try again.",
	"That chapter",
	"That link could not be opened.",
	"That note is too long to save.",
	"That position could not be opened.",
	"That reading position could not be opened.",
	"That selection is too long to save as an annotation.",
	"The annotation could not be created.",
	"The annotation could not be deleted.",
	"The annotation could not be saved.",
	"The annotation response was incomplete.",
	"The audiobook stream could not be loaded.",
	"The audiobook stream could not be opened.",
	"The audiobook stream response is incomplete.",
	"The audiobook stream timed out.",
	"The book could not be prepared for offline sync.",
	"The book has no reading work to sync.",
	"The destination opened, but could not be saved on this device.",
	"The destination opened, but could not be saved. Try taking it again.",
	"The destination opened, but this sync choice could not be saved. Try taking it again.",
	"The download was cancelled.",
	"The export could not be built. Try the download link.",
	"The furthest position could not be forgotten.",
	"The note could not be created.",
	"The offline account changed while signing in.",
	"The other position could not be taken.",
	"The page moved. Open sync again before choosing.",
	"The position from your other device cannot be opened in this copy of the book. Keeping this page sends it instead.",
	"The prompt could not be copied.",
	"The publication changed while it was being downloaded.",
	"The publication changed. Open the book again from your library.",
	"The publication contains a non-local resource link.",
	"The publication contains invalid markup.",
	"The publication has no complete resource graph.",
	"The publication has no positions or package document.",
	"The publication has no usable positions.",
	"The publication links are invalid.",
	"The publication manifest could not be downloaded.",
	"The publication resource prefix is invalid.",
	"The reader credential changed. Open the book again from your library.",
	"The reader credential changed. Open the book again.",
	"The reader's script policy is missing.",
	"The reading account or device changed.",
	"The reading credential changed.",
	"The reading position changed. Open sync again before choosing.",
	"The reading state response is incomplete.",
	"The same page, but not the same spot. The passage below is what the other device had on screen.",
	"The saved CFI does not name a chapter.",
	"The saved copy will be deleted.",
	"The saved position could not be reached.",
	"The saved position does not name a chapter.",
	"The selected text has no package spine item.",
	"The selected text is not in a reading section.",
	"The server could not be reached. Your reading is safe here and will be sent when it can.",
	"The server has an older copy of this device's own position. Nothing else has read this book, so this page is simply on its way up.",
	"The server returned an invalid furthest floor.",
	"The shelf could not be refreshed.",
	"The upload failed (the server answered %s).",
	"The upload was interrupted. Check your connection and try again.",
	"This account changed. Reopen the reader before saving more positions.",
	"This annotation changed elsewhere. Choose OK to keep your local version, or Cancel to use the server version.",
	"This audiobook could not be prepared.",
	"This book is already open in another tab.",
	"This book is not available offline.",
	"This book is not syncing on this device.",
	"This browser cannot safely claim an offline reading session.",
	"This browser would not copy the prompt.",
	"This browser would not switch to full screen.",
	"This copy is offline. Your reading is saved here and syncs when this device is next online.",
	"This device and another device are in different places in this book.",
	"This device has read further than your other one.",
	"This device is at %s; another device reached %s. Which one is where you are?",
	"This offline account is no longer active.",
	"This offline copy belongs to an expired sign-in.",
	"This page could not be saved. The furthest position was not forgotten.",
	"This page could not be saved. The furthest position was not taken.",
	"This page could not be sent, so nothing was settled. Try again in a moment.",
	"This page could not be sent, so the other position was not taken. Try again in a moment.",
	"This position changed while it was syncing. Retrying with a new operation.",
	"This publication could not be opened.",
	"This reading position could not be saved on this device.",
	"This reading progress could not be saved on this device.",
	"This reading session could not be saved on this device.",
	"This sync choice could not be saved.",
	"Try again",
	"Try again: waiting to sync",
	"Unavailable publication resource",
	"Unknown reading section.",
	"Upload %s books",
	"Upload 1 book",
	"Uploaded %s, %s failed.",
	"Untitled book",
	"Uploading %s of %s…",
	"Uploading…",
	"Uploading… %s%%",
	"Using estimated position",
	"Waiting to sync",
	"Within a whisker of each other, but not the same spot. The passage below is what the other device had on screen.",
	"You're offline, your library will be back when you reconnect.",
	"Your other device has read further than this one.",
	"Your session expired. Reload the page to keep saving your place.",
	"a month ago",
	"a year ago",
	"an hour ago",
	"annotation",
	"change not acknowledged",
	"just now",
	"missing acknowledgement",
	"of %s",
	"reading change",
	"reading position",
	"reading session",
	"revision conflict",
	"saved for offline.",
	"session rejected",
	"this audiobook cannot be played right now",
	"this book could not be opened",
	"this position id is already used by a different position",
	"yesterday",
	"“%s” stays on this device.",
	"“%s” was removed from this device.",
}

// jsCatalog is the JSON those scripts read: the keys this language
// translates, and nothing else. English is the key itself, so an
// English page sends an empty object and the scripts show their source
// text.
func (l Lang) jsCatalog() string {
	if l != langZH {
		return "{}"
	}
	return zhJSCatalog()
}

// zhJSCatalog is built once: it is the same bytes on every page and on
// every request, and marshalling it per response would be paying for a
// constant.
var zhJSCatalog = sync.OnceValue(func() string {
	out := make(map[string]string, len(jsKeys))
	for _, k := range jsKeys {
		if zh, ok := zhMessages[k]; ok {
			out[k] = zh
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(b)
})

// readerPromptPlaceholderList is the list of placeholders under the
// prompt field, joined the way the language joins a list. The tokens
// themselves are not translated: they are what the reader types.
func readerPromptPlaceholderList(l Lang) string {
	if l == langZH {
		return "{title}、{author}、{series}、{chapter}、{page}、{pages}、{percent} 和 {text}。"
	}
	return readerPromptPlaceholders + "."
}
