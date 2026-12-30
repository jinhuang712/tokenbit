package pages

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

func english(t *testing.T) {
	t.Helper()
	inEnglish.Store(true)
	t.Cleanup(func() { inEnglish.Store(false) })
}

func chinese(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool {
		return unicode.Is(unicode.Han, r) || strings.ContainsRune("，。：；（）、“”", r)
	})
}

// pairOf finds the English text beside a Chinese one: the next argument of a
// call, or the next field of a pair.
func pairOf(parents []ast.Node, node ast.Node) (ast.Expr, bool) {
	for _, parent := range slices.Backward(parents) {
		var beside []ast.Expr
		switch p := parent.(type) {
		case *ast.CallExpr:
			beside = p.Args
		case *ast.CompositeLit:
			beside = p.Elts
		}
		i := slices.IndexFunc(beside, func(e ast.Expr) bool { return e.Pos() <= node.Pos() && node.End() <= e.End() })
		if i >= 0 && i+1 < len(beside) && saysEnglish(beside[i+1]) {
			return beside[i+1], true
		}
	}
	return nil, false
}

func saysEnglish(e ast.Expr) bool {
	lit, ok := e.(*ast.BasicLit)
	return !ok || lit.Kind == token.STRING && !chinese(lit.Value) // else worked out as the app runs
}

var verb = regexp.MustCompile(`%(?:\[\d+\])?[.\d]*[a-z]`)

// A Chinese text without an English one would show up as it is in an English
// window.
func TestEveryTextIsInBothLanguages(t *testing.T) {
	files := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var parents []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				parents = parents[:len(parents)-1]
				return true
			}
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && chinese(lit.Value) {
				found++
				checkPair(t, files, parents, lit)
			}
			parents = append(parents, n)
			return true
		})
	}
	if found < 300 {
		t.Errorf("only %d Chinese texts, so the search has gone wrong", found)
	}
}

func checkPair(t *testing.T, files *token.FileSet, parents []ast.Node, lit *ast.BasicLit) {
	t.Helper()
	at := files.Position(lit.Pos())
	pair, ok := pairOf(parents, lit)
	if !ok {
		t.Errorf("%s: %s has no English text beside it", at, lit.Value)
		return
	}
	text, ok := pair.(*ast.BasicLit)
	if !ok {
		return
	}
	zh, errZH := strconv.Unquote(lit.Value)
	en, errEN := strconv.Unquote(text.Value)
	if errZH != nil || errEN != nil {
		t.Fatal(at, errZH, errEN)
	}
	if a, b := verb.FindAllString(zh, -1), verb.FindAllString(en, -1); len(b) > 0 && !slices.Equal(a, b) {
		t.Errorf("%s: %q takes %v and %q takes %v", at, zh, a, en, b)
	}
}

func TestEnglishSentencesPutTheVerbFirst(t *testing.T) {
	english(t)
	now := time.Date(2026, 12, 23, 13, 0, 0, 0, time.Local)
	for _, c := range []struct{ got, want string }{
		{pnResetText(now.Add(45*time.Minute), now).String(), "resets in 45 min"},
		{pnResetText(now.Add(65*time.Minute), now).String(), "resets in 1h 5m"},
		{pnResetText(now.Add(5*time.Hour), now).String(), "resets today 18:00"},
		{pnResetText(now.Add(21*time.Hour), now).String(), "resets tomorrow 10:00"},
		{pnResetText(now.Add(72*time.Hour), now).String(), "resets Sat Dec 26, 13:00"},
		{pnExhaustText(now, now).String(), "may run out any time"},
		{pnExhaustText(now.Add(96*time.Hour), now).String(), "may run out Sun Dec 27"},
		{pnAgo(now.Add(-3*time.Hour), now), "3h ago"},
		{backText(secondsPerHour), "1 hour ago"},
		{backText(2 * secondsPerDay), "2 days ago"},
		{Amount(1, "次请求", "request"), "1 request"},
		{Amount(1234, "次请求", "request"), "1,234 requests"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// Every page in English shows no Chinese, neither on it nor in its labels.
func TestEnglishPagesShowNoChinese(t *testing.T) {
	english(t)
	for name, v := range map[string]*Screen{
		"subscription": subscriptionScreen(), "models": modelsScreen(t), "speed": speedScreen(t),
		"ledger": ledgerScreen(), "report": reportScreen(), "settings": configScreen(),
	} {
		v.Aliases = nil // the reader's own words
		for i := range v.Windows {
			v.Windows[i].Status, v.Windows[i].Origin = "Weekly window", "log"
		}
		tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, leastWidth, MinHeight, ui.TesterOptions{Now: overviewNow})
		texts := tt.Texts()
		for _, node := range tt.AccessAll() {
			texts = append(texts, node.Name, node.Description)
		}
		for _, text := range texts {
			if chinese(text) {
				t.Errorf("%s shows %q", name, text)
			}
		}
		tt.Close()
	}
}
