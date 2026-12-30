package pages

import (
	"cmp"
	"hash/fnv"
	"slices"
	"strings"
	"sync/atomic"

	s "github.com/egoist/mygo/style"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// How the clients and the subscriptions look: their names, logos and colours,
// as the catalog of the report describes them. An adapter can bring some that
// nothing here has heard of. They get a look of their own, and never that of a
// built-in tool.

// shownCatalog is the catalog of the figures on show. Each screen brings it.
var shownCatalog atomic.Pointer[meter.Catalog]

// UseCatalog has the texts from now on name what this catalog describes.
func UseCatalog(c meter.Catalog) {
	c = c.OrBuiltin()
	shownCatalog.Store(&c)
}

func pnCatalog() meter.Catalog {
	if c := shownCatalog.Load(); c != nil {
		return *c
	}
	return meter.BuiltinCatalog()
}

// toolTokens are the colours of the built-in tools, in the order of the tools.
var toolTokens = [toolKinds]string{"claude", "chatgpt", "google", "opencode"}

const spareToneCount = 6

// pnSpareTones are the colours of everything that an adapter brings. They are of
// the palette that all charts share: the buckets that no tool has, and then deep
// variances, which stay clear of the base that a tool is shown in.
var pnSpareTones = [spareToneCount]struct {
	token string
	tone  s.Color
}{
	{"teal", pnBuckets[bucketLagoon].base()}, {"plum", pnBuckets[bucketAmethyst].base()}, {"ochre", pnBuckets[bucketOchre].variance(2)},
	{"steel", pnBuckets[bucketLagoon].variance(2)}, {"moss", pnBuckets[bucketJade].variance(2)}, {"rose", pnBuckets[bucketRose].base()},
}

// toneFor is the colour that a token names. Without one, the ID picks a spare
// colour, the same on every page and at every start.
func toneFor(token, id string) s.Color {
	if kind := slices.Index(toolTokens[:], token); kind >= 0 {
		return pnTools[kind]
	}
	for _, spare := range pnSpareTones {
		if spare.token == token {
			return spare.tone
		}
	}
	sum := fnv.New32a()
	_, _ = sum.Write([]byte(id))
	return pnSpareTones[sum.Sum32()%spareToneCount].tone
}

func clientTone(id string) s.Color {
	d, _ := pnCatalog().Client(id)
	return toneFor(d.ColorToken, id)
}

func subscriptionTone(id string) s.Color {
	d, _ := pnCatalog().Subscription(id)
	return toneFor(d.ColorToken, id)
}

// textOf is a text of the catalog in the reader's language, or in the other
// one when it has no translation.
func textOf(t meter.LocalizedText) string { return cmp.Or(Say(t.ZH, t.EN), t.EN, t.ZH) }

func pnClientName(id string) string {
	if id == "" {
		return Say("未知工具", "Unknown tool")
	}
	d, _ := pnCatalog().Client(id)
	return cmp.Or(textOf(d.Name), d.ShortName, id)
}

// toolName is the name of a client beside its figures, where room is short.
func toolName(id string) string {
	d, _ := pnCatalog().Client(id)
	return cmp.Or(d.ShortName, pnCut(pnClientName(id), 16))
}

// SubscriptionName is the name of a subscription for people.
func SubscriptionName(id string) string {
	switch id {
	case "multiple":
		return Say("多个订阅", "Several plans")
	case meter.Unknown:
		return Say("未归属", "Unassigned")
	}
	d, _ := pnCatalog().Subscription(id)
	return cmp.Or(textOf(d.Name), pnCut(id, 16))
}

// neutralLogo stands for what has no logo here.
const neutralLogo = "ui/model"

// logoName is the logo file of a client, a subscription or a model's maker. The
// files in folders are the icons of the interface, which stand for nobody.
func logoName(id string) string {
	c := pnCatalog()
	client, _ := c.Client(id)
	sub, _ := c.Subscription(id)
	provider, _ := c.Provider(id)
	name := cmp.Or(client.Icon, sub.Icon, provider.Icon, id)
	if strings.ContainsAny(name, `/\`) || iconFile(name) == nil {
		return neutralLogo
	}
	return name
}

// external reports the ID of something that an adapter brings.
func external(id string) bool {
	_, _, ok := meter.ParseExtID(id)
	return ok
}

// readingLogo names what the logo beside a quota is of: the client that it was
// read with. An adapter can read one with the login of a built-in tool, which
// does not make it a quota of that tool.
func readingLogo(client, sub string) string {
	if !external(sub) || external(client) && logoName(sub) == neutralLogo {
		return client
	}
	return sub
}

// inCatalogOrder sorts IDs as the catalog lists them, then by themselves.
func inCatalogOrder(ids []string, rank func(id string) int) []string {
	slices.SortFunc(ids, func(a, b string) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a, b)) })
	return ids
}
