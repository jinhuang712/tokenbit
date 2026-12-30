package pages

import (
	"math"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
)

// linear is a colour as amounts of light.
func linear(c s.Color) [3]float64 {
	var out [3]float64
	for i, v := range []uint8{c.R, c.G, c.B} {
		x := float64(v) / 255
		if out[i] = x / 12.92; x > .04045 {
			out[i] = math.Pow((x+.055)/1.055, 2.4)
		}
	}
	return out
}

// contrast is the one of WCAG, from 1 to 21.
func contrast(a, b s.Color) float64 {
	light := func(c s.Color) float64 {
		rgb := linear(c)
		return .2126*rgb[0] + .7152*rgb[1] + .0722*rgb[2] + .05
	}
	return max(light(a), light(b)) / min(light(a), light(b))
}

// oklab places a colour so that distances are what the eye tells apart.
func oklab(c s.Color) [3]float64 {
	rgb := linear(c)
	l := math.Cbrt(.4122214708*rgb[0] + .5363325363*rgb[1] + .0514459929*rgb[2])
	m := math.Cbrt(.2119034982*rgb[0] + .6806995451*rgb[1] + .1073969566*rgb[2])
	n := math.Cbrt(.0883024619*rgb[0] + .2817188376*rgb[1] + .6299787005*rgb[2])
	return [3]float64{
		.2104542553*l + .7936177850*m - .0040720468*n,
		1.9779984951*l - 2.4285922050*m + .4505937099*n,
		.0259040371*l + .7827717662*m - .8086757660*n,
	}
}

func chroma(c s.Color) float64 {
	lab := oklab(c)
	return math.Hypot(lab[1], lab[2])
}

func apart(a, b s.Color) float64 {
	x, y := oklab(a), oklab(b)
	return math.Hypot(math.Hypot(x[0]-y[0], x[1]-y[1]), x[2]-y[2])
}

func TestPaletteIsClearOnTheGround(t *testing.T) {
	for _, b := range pnBuckets {
		for i, least := range []float64{4.8, 4.8, 3.3} {
			if got := contrast(b.variance(i), pnBase); got < least {
				t.Errorf("%s %d: contrast %.2f, want %.1f", b.name, i, got, least)
			}
			if got := chroma(b.variance(i)); got < .0895 {
				t.Errorf("%s %d: chroma %.3f is close to grey", b.name, i, got)
			}
		}
		if got := contrast(b.base().Alpha(.8).Over(pnBase), pnBase); got < 3.5 {
			t.Errorf("%s: contrast %.2f as a block", b.name, got)
		}
	}
}

func TestPaletteColoursStayApart(t *testing.T) {
	for i, a := range pnBuckets {
		for x := range a.tones {
			for y := range x {
				if got := apart(a.variance(x), a.variance(y)); got < .09 {
					t.Errorf("%s: %d and %d are %.3f apart", a.name, y, x, got)
				}
			}
		}
		for _, b := range pnBuckets[:i] {
			if got := apart(a.base(), b.base()); got < .095 {
				t.Errorf("%s and %s are %.3f apart", a.name, b.name, got)
			}
			for x := range a.tones {
				for y := range b.tones {
					if got := apart(a.variance(x), b.variance(y)); got < .075 {
						t.Errorf("%s %d and %s %d are %.3f apart", a.name, x, b.name, y, got)
					}
				}
			}
		}
	}
}

func TestPaletteVariancesGoRound(t *testing.T) {
	b := pnBuckets[bucketJade]
	for i, want := range map[int]int{-4: 2, -3: 0, -1: 2, 0: 0, 2: 2, 3: 0, 4: 1} {
		if got := b.variance(i); got != b.tones[want] {
			t.Errorf("%d: %v, want %v", i, got, b.tones[want])
		}
	}
}

// A subscription has the same colour in its line as its tool has in the blocks.
func TestPaletteIsOneForToolsAndSubscriptions(t *testing.T) {
	week := weekDays{subs: weekSubs(nil)}
	tones := week.tones()
	for sub, bucket := range map[string]int{"claude": bucketTerracotta, "chatgpt": bucketJade, "google-ai-ultra": bucketCobalt, "opencode-go": bucketOchre} {
		if want := pnBuckets[bucket].base(); ledgerTone(sub) != want || tones[week.kind(sub)] != want {
			t.Errorf("%s: %v in the ledger, %v in the report, want %v", sub, ledgerTone(sub), tones[week.kind(sub)], want)
		}
	}
}

func TestPaletteGivesEachMakerABucket(t *testing.T) {
	for name, c := range map[string]struct {
		used map[string]int64
		want []makerBucket
	}{
		"nothing used": {nil, nil},
		"the reserved ones do not go by use": {
			map[string]int64{"gemini": 9, "claude": 1, "openai": 5, "": 20},
			[]makerBucket{{"claude", bucketTerracotta}, {"openai", bucketJade}, {"gemini", bucketCobalt}, {"", bucketOchre}},
		},
		"a reserved one stays free": {
			map[string]int64{"openai": 5, "grok": 9},
			[]makerBucket{{"openai", bucketJade}, {"grok", bucketOchre}},
		},
		"preferred ones": {
			map[string]int64{"kimi": 4, "qwen": 3, "deepseek": 2, "zai": 1},
			[]makerBucket{{"kimi", bucketRose}, {"qwen", bucketLagoon}, {"deepseek", bucketAmethyst}, {"zai", bucketOchre}},
		},
		"a preferred one is kept from a larger maker": {
			map[string]int64{"grok": 9, "zai": 5, "": 1},
			[]makerBucket{{"grok", bucketAmethyst}, {"zai", bucketOchre}, {"", bucketLagoon}},
		},
		"as much use goes by name": {
			map[string]int64{"mimo": 1, "grok": 1, "minimax": 1},
			[]makerBucket{{"grok", bucketOchre}, {"mimo", bucketAmethyst}, {"minimax", bucketLagoon}},
		},
		"six makers": {
			map[string]int64{"claude": 1, "openai": 1, "gemini": 1, "deepseek": 9, "qwen": 7, "kimi": 6},
			[]makerBucket{{"claude", bucketTerracotta}, {"openai", bucketJade}, {"gemini", bucketCobalt}, {"deepseek", bucketAmethyst}, {"qwen", bucketLagoon}, {"kimi", bucketRose}},
		},
		"a seventh maker joins the others with the sixth": {
			map[string]int64{"claude": 1, "openai": 1, "gemini": 1, "deepseek": 9, "zai": 8, "qwen": 7, "kimi": 6},
			[]makerBucket{{"claude", bucketTerracotta}, {"openai", bucketJade}, {"gemini", bucketCobalt}, {"deepseek", bucketAmethyst}, {"zai", bucketOchre}, {"", bucketLagoon}},
		},
		"unknown makers count as one of the six": {
			map[string]int64{"claude": 1, "openai": 1, "gemini": 1, "deepseek": 9, "qwen": 7, "kimi": 6, "": 1},
			[]makerBucket{{"claude", bucketTerracotta}, {"openai", bucketJade}, {"gemini", bucketCobalt}, {"deepseek", bucketAmethyst}, {"qwen", bucketLagoon}, {"", bucketOchre}},
		},
		"unknown makers need a spare one": {
			map[string]int64{"claude": 1, "deepseek": 9, "zai": 8, "qwen": 7, "kimi": 6, "": 1},
			[]makerBucket{{"claude", bucketTerracotta}, {"deepseek", bucketAmethyst}, {"zai", bucketOchre}, {"qwen", bucketLagoon}, {"", bucketRose}},
		},
		"the smallest join the others": {
			map[string]int64{"claude": 1, "deepseek": 9, "zai": 8, "qwen": 7, "kimi": 6, "grok": 5},
			[]makerBucket{{"claude", bucketTerracotta}, {"deepseek", bucketAmethyst}, {"zai", bucketOchre}, {"qwen", bucketLagoon}, {"", bucketRose}},
		},
		"makers without tokens": {
			map[string]int64{"claude": 0, "openai": 5, "deepseek": 4, "qwen": 3, "kimi": 2, "zai": 1, "grok": 0, "mimo": -1, "": 0},
			[]makerBucket{{"openai", bucketJade}, {"deepseek", bucketAmethyst}, {"qwen", bucketLagoon}, {"kimi", bucketRose}, {"zai", bucketOchre}},
		},
	} {
		if got := assignBuckets(c.used); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
