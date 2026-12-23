package main

import (
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
)

// The interface speaks English and Chinese. Both texts stand side by side
// where they are shown, so that a change to one meets the other.

// inEnglish is set once, before the first text is shown.
var inEnglish atomic.Bool

// chooseLanguage follows the languages that the reader has set for the
// computer, or for this app: Chinese for those who read it, else English.
func chooseLanguage() {
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant")
	inEnglish.Store(!strings.HasPrefix(mygo.App.Locale(), "zh"))
}

// say picks the text of the reader's language.
func say(zh, en string) string {
	if inEnglish.Load() {
		return en
	}
	return zh
}

// words are a text that is written down before the language is known.
type words struct{ zh, en string }

func (w words) String() string { return say(w.zh, w.en) }

// named is one of the things that a switch or a table can name.
type named struct {
	key  string
	name words
}

// amount counts things. The English name is the one of a single thing.
func amount(n int64, zh, en string) string {
	if n != 1 {
		en += "s"
	}
	return pnComma(n) + " " + say(zh, en)
}

// The layouts of a day and of a minute in it.
func dayLayout() string    { return say("01/02", "Jan 2") }
func minuteLayout() string { return say("01/02 15:04", "Jan 2, 15:04") }
