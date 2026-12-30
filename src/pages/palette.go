package pages

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
)

// The colours of the charts. A bucket is one hue in three variances, all of
// them clear on pnBase both as blocks and as thin lines.
const (
	bucketTerracotta = iota // Claude
	bucketJade              // OpenAI
	bucketCobalt            // Google
	bucketOchre             // OpenCode, and the first spare one for models
	bucketAmethyst
	bucketLagoon
	bucketRose
	bucketCount
)

type colorBucket struct {
	name  string
	tones [3]s.Color // the base, a brighter one and a deeper one
}

func (b colorBucket) base() s.Color { return b.tones[0] }

// variance goes round, in both directions.
func (b colorBucket) variance(i int) s.Color {
	n := len(b.tones)
	return b.tones[(i%n+n)%n]
}

var pnBuckets = [bucketCount]colorBucket{
	bucketTerracotta: {"terracotta", [3]s.Color{s.Hex("#d77759"), s.Hex("#f3aa85"), s.Hex("#b35f48")}},
	bucketJade:       {"jade", [3]s.Color{s.Hex("#63ba84"), s.Hex("#a0d8a1"), s.Hex("#359471")}},
	bucketCobalt:     {"cobalt", [3]s.Color{s.Hex("#6396e2"), s.Hex("#8ac4fa"), s.Hex("#5d76bf")}},
	bucketOchre:      {"ochre", [3]s.Color{s.Hex("#c8b05a"), s.Hex("#ddd489"), s.Hex("#a9873c")}},
	bucketAmethyst:   {"amethyst", [3]s.Color{s.Hex("#ad87d9"), s.Hex("#c6b4fa"), s.Hex("#8f68b0")}},
	bucketLagoon:     {"lagoon", [3]s.Color{s.Hex("#3fb7c7"), s.Hex("#7bd9de"), s.Hex("#258ea7")}},
	bucketRose:       {"rose", [3]s.Color{s.Hex("#d376a0"), s.Hex("#eda8d3"), s.Hex("#ad5c80")}},
}

// pnTools are the colours of the tools, and of the subscriptions they use.
var pnTools = [toolKinds]s.Color{
	pnBuckets[bucketTerracotta].base(),
	pnBuckets[bucketJade].base(),
	pnBuckets[bucketCobalt].base(),
	pnBuckets[bucketOchre].base(),
}

// makerBucket is a maker in the chart of the models and its colours.
type makerBucket struct {
	maker  string // the logo, empty for all the other models together
	bucket int
}

// reservedBuckets belong to one maker each, also while it is not in the chart.
var reservedBuckets = []makerBucket{{"claude", bucketTerracotta}, {"openai", bucketJade}, {"gemini", bucketCobalt}}

// spareBuckets go to the other makers, in this order.
var spareBuckets = []int{bucketOchre, bucketAmethyst, bucketLagoon, bucketRose}

// preferredSpares let a maker keep its colour from one range to the next.
var preferredSpares = map[string]int{"zai": bucketOchre, "deepseek": bucketAmethyst, "qwen": bucketLagoon, "kimi": bucketRose}

// assignBuckets gives each maker that was used a bucket of its own: first the
// makers with a reserved one, then the largest others that fit. The smaller
// ones join the models of unknown makers, which come last. Of those that fit,
// the ones that prefer a spare bucket choose first, so that their colours stay
// the same from one range to the next.
func assignBuckets(used map[string]int64) []makerBucket {
	other := used[""] > 0
	extra := slices.DeleteFunc(largestFirst(used), func(maker string) bool { return maker == "" || used[maker] <= 0 })
	out, extra := claimReserved(extra)
	if room := min(len(spareBuckets), maxChartShades-len(out)); len(extra) > room || len(extra) == room && other {
		extra, other = extra[:room-1], true
	}
	if other {
		extra = append(extra, "")
	}
	return append(out, assignSpares(extra)...)
}

func claimReserved(extra []string) (out []makerBucket, rest []string) {
	for _, m := range reservedBuckets {
		if i := slices.Index(extra, m.maker); i >= 0 {
			out, extra = append(out, m), slices.Delete(extra, i, i+1)
		}
	}
	return out, extra
}

func assignSpares(extra []string) []makerBucket {
	free := slices.Clone(spareBuckets)
	claimed := map[string]int{}
	for _, maker := range extra {
		bucket, ok := preferredSpares[maker]
		if i := slices.Index(free, bucket); ok && i >= 0 {
			claimed[maker], free = bucket, slices.Delete(free, i, i+1)
		}
	}
	out := make([]makerBucket, 0, len(extra))
	for _, maker := range extra {
		bucket, ok := claimed[maker]
		if !ok {
			bucket, free = free[0], free[1:]
		}
		out = append(out, makerBucket{maker, bucket})
	}
	return out
}

// largestFirst sorts names by use.
func largestFirst(used map[string]int64) []string {
	return slices.SortedFunc(maps.Keys(used), func(a, b string) int {
		return cmp.Or(cmp.Compare(used[b], used[a]), strings.Compare(a, b))
	})
}

// apartTones gives models that share a colour one each. The first of them keeps
// it. The others get one of the same maker as long as any is free, and then one
// of a maker that is not there.
func apartTones(tones []s.Color) []s.Color {
	out := slices.Clone(tones)
	for i, tone := range out {
		if slices.Contains(out[:i], tone) {
			out[i], _ = freeTone(out, tone)
			if out[i] == tone {
				out[i] = spareTone(out)
			}
		}
	}
	return out
}

// freeTone is a colour of the same bucket that is not taken.
func freeTone(taken []s.Color, tone s.Color) (s.Color, bool) {
	for _, bucket := range pnBuckets {
		if !slices.Contains(bucket.tones[:], tone) {
			continue
		}
		for _, other := range bucket.tones {
			if !slices.Contains(taken, other) {
				return other, true
			}
		}
	}
	return tone, false
}

// spareTone is a colour of any bucket that is not taken, those of no maker
// first.
func spareTone(taken []s.Color) s.Color {
	for i := range pnBuckets[0].tones {
		for bucket := range pnBuckets {
			if tone := pnBuckets[len(pnBuckets)-1-bucket].tones[i]; !slices.Contains(taken, tone) {
				return tone
			}
		}
	}
	return pnBright
}
