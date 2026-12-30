package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/pages"
)

func accountKeys(names ...string) []pages.AccountKey {
	out := make([]pages.AccountKey, len(names))
	for i, name := range names {
		out[i] = pages.AccountKey{Subscription: "chatgpt", Account: name}
	}
	return out
}

// orderFile is what the file of the order holds, which has to be the only one.
func orderFile(t *testing.T, dir string) string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != accountOrderFile {
		t.Error("the folder holds", files, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(accountOrderFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheOrderIsKept(t *testing.T) {
	dir := t.TempDir()
	if got := readAccountOrder(dir); got != nil {
		t.Fatal("without a file the order is", got)
	}
	order := append(accountKeys("b", "a"), pages.AccountKey{Subscription: "claude", Account: "a"})
	for _, keys := range [][]pages.AccountKey{order, accountKeys("名字", "a@b.c"), accountKeys("a")} {
		if err := saveAccountOrder(dir, keys); err != nil {
			t.Fatal(err)
		}
		if got := readAccountOrder(dir); !slices.Equal(got, keys) {
			t.Errorf("%v came back as %v", keys, got)
		}
	}
	if got := orderFile(t, dir); got != `{"accounts":[{"subscription":"chatgpt","account":"a"}]}`+"\n" {
		t.Errorf("the file holds %q", got)
	}
	if err := saveAccountOrder(dir, nil); err != nil || readAccountOrder(dir) != nil {
		t.Error("the default order does not come back", err)
	}
	if got := orderFile(t, dir); got != `{"accounts":[]}`+"\n" {
		t.Errorf("the file of the default order holds %q", got)
	}
}

func TestADamagedOrderIsTheDefaultOne(t *testing.T) {
	const one = `{"subscription":"chatgpt","account":"a"}`
	for text, want := range map[string]int{
		"": 0, "{": 0, "null": 0, "[]": 0, "7": 0, "{}": 0, `{"accounts":null}`: 0, `{"accounts":"a"}`: 0, `{"accounts":[7]}`: 0,
		`{"accounts":[` + one + `]`: 0, `{"accounts":[{"subscription":7,"account":"a"}]}`: 0,
		`{"accounts":[` + one + `]}` + strings.Repeat(" ", accountOrderFileLimit): 0,
		// What names an account is kept from among what does not.
		`{"accounts":[{},` + one + `,{"subscription":"chatgpt"},{"account":"a"},` + one + `,{"subscription":"chatgpt","account":"a\n"}]}`: 1,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, accountOrderFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := readAccountOrder(dir); len(got) != want || want == 1 && got[0] != accountKeys("a")[0] {
			t.Errorf("%.60q gives %v", text, got)
		}
		if err := saveAccountOrder(dir, accountKeys("b")); err != nil || !slices.Equal(readAccountOrder(dir), accountKeys("b")) {
			t.Errorf("%.60q is not replaced: %v", text, err)
		}
	}
	if got := readAccountOrder(filepath.Join(t.TempDir(), "missing")); got != nil {
		t.Error("without a folder the order is", got)
	}
}

func TestAnOrderThatCannotBeSavedLeavesNothing(t *testing.T) {
	if saveAccountOrder(filepath.Join(t.TempDir(), "missing"), accountKeys("a")) == nil {
		t.Error("saved into a folder that is not there")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, accountOrderFile, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if saveAccountOrder(dir, accountKeys("a")) == nil {
		t.Error("saved over a folder")
	}
	if got := readAccountOrder(dir); got != nil {
		t.Error("a folder gives", got)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Error("the folder holds", files, err)
	}

	// An order that is too long to be read again is not written.
	var long []pages.AccountKey
	for i := range 400 {
		long = append(long, accountKeys(strings.Repeat("x", 200)+string(rune('一'+i)))...)
	}
	dir = t.TempDir()
	if err := saveAccountOrder(dir, accountKeys("a")); err != nil {
		t.Fatal(err)
	}
	if saveAccountOrder(dir, long) == nil || !slices.Equal(readAccountOrder(dir), accountKeys("a")) {
		t.Error("the order of before is gone")
	}
}

func TestALinkIsNoOrder(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	if err := saveAccountOrder(other, accountKeys("a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(other, accountOrderFile), filepath.Join(dir, "other.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other.json", filepath.Join(dir, accountOrderFile)); err != nil {
		t.Skip("no links here:", err)
	}
	if got := readAccountOrder(dir); got != nil {
		t.Error("follows a link to", got)
	}
}

// quotas is a screen with three accounts, the most urgent first.
func quotas() *pages.Screen {
	now := time.Now()
	v := &pages.Screen{Now: now, Checked: now, From: now.Add(-time.Hour), Until: now, Aliases: map[string]string{}}
	for i, name := range []string{"one", "two", "three"} {
		left := float64(10 + 20*i)
		v.Aliases["account "+name] = name
		v.Windows = append(v.Windows, pages.Allowance{
			Client: "codex", Subscription: "chatgpt", Account: "account " + name, Minutes: 10080, Length: "7d",
			AsOf: now.Add(-time.Minute), Reset: now.Add(24 * time.Hour), Remaining: &left,
		})
	}
	return v
}

// The window and the panel share one order, which the next start finds again.
func TestTheWindowAndThePanelShareTheOrder(t *testing.T) {
	dir := t.TempDir()
	d := openDesk(t, dir)
	onMain(func() {
		d.gate.Arrive(quotas())
		d.bar.view.Set(quotas())
		window := ui.NewTester(d.view, pages.WindowWidth, 1400)
		defer window.Close()
		panel := ui.NewTester(d.bar.draw, pages.GlanceWidth, 600)
		defer panel.Close()
		shows := func(tt *ui.Tester) string {
			tt.Advance(time.Second)
			names := []string{"one", "two", "three"}
			slices.SortFunc(names, func(a, b string) int {
				at, _ := tt.Find(a)
				other, _ := tt.Find(b)
				return int(at.Y - other.Y)
			})
			return strings.Join(names, " ")
		}
		drag := func(tt *ui.Tester, name, over string) {
			from, _ := tt.Find(name)
			to, _ := tt.Find(over)
			at := from.Center()
			tt.Press(at, 0)
			tt.MoveTo(ui.Point{X: at.X, Y: at.Y - 6})
			at.Y = to.Center().Y - 5
			tt.MoveTo(at)
			tt.Release(at)
		}
		check := func(what, want string) {
			t.Helper()
			if inWindow, inPanel := shows(window), shows(panel); inWindow != want || inPanel != want {
				t.Errorf("%s: %q in the window and %q in the panel", what, inWindow, inPanel)
			}
		}
		check("at first", "one two three")
		drag(panel, "three", "one")
		check("dragged in the panel", "three one two")
		if got := readAccountOrder(dir); !slices.Equal(got, accountKeys("account three", "account one", "account two")) {
			t.Error("the file holds", got)
		}
		drag(window, "two", "one")
		check("dragged in the window", "three two one")
	})
	quitDesk(d)
	again := launchDesk(t, dir)
	onMain(func() {
		want := accountKeys("account three", "account two", "account one")
		if !slices.Equal(again.order.Keys(), want) || again.bar.order != again.order {
			t.Error("the next start has", again.order.Keys())
		}
		if err := again.order.Reset(); err != nil || readAccountOrder(dir) != nil || again.order.HasCustom() {
			t.Error("the order stays after a reset", err)
		}
	})
}
