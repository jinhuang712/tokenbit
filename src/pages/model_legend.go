package pages

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The legends of the charts of models. The pointer on a colour lights it in the
// chart, and a click leaves only that one lit until the next click.

const (
	pnLegendTall  = 20
	pnLegendBleed = 3                  // of the ground of a colour past its name
	pnLegendRoom  = maxChartShades + 1 // colours, with that of the others
	pnNamedWhole  = 2                  // picked models that the line has room for with their figures
)

// modelLegend are the colours of a chart, and what a click on one does.
type modelLegend struct {
	view    string
	shades  []modelShade
	page    *modelPage
	hasRow  func(model string) bool
	tip     func(modelShade) chartTip
	figures func(modelShade) // of a colour that is alone, nil without
}

func (l modelLegend) entry(shade modelShade) legendEntry {
	return legendEntry{l.view, shade.models[0]}
}

// draw names all colours, or what is picked.
func (l modelLegend) draw(lit []modelShade) {
	if len(lit) > 0 {
		l.drawPicked(lit)
		return
	}
	l.drawAll()
	for range pnLegendRoom - len(l.shades) {
		pnFocus.skip()
	}
}

func (l modelLegend) drawAll() { pnShadeNames(l.shades, l.drawEntry) }

// pnShadeNames has the colours of one maker behind its logo. Where the line is
// full the names of models get shorter, but not the word for the others.
func pnShadeNames(shades []modelShade, entry func(shade modelShade, beside float32)) {
	apart, beside := legendGaps(len(shades))
	ui.Row().Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(9)).Children(func() {
		for len(shades) > 0 {
			count := 1
			for count < len(shades) && shades[count].maker == shades[0].maker {
				count++
			}
			pnMakerNames(shades[:count], apart, func(shade modelShade) { entry(shade, beside) })
			shades = shades[count:]
		}
	})
}

func pnMakerNames(shades []modelShade, apart float32, entry func(modelShade)) {
	maker := shades[0].maker
	var shrink float32 = 1
	if maker == "" && len(shades[0].models) > 1 {
		shrink = 0
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(apart), s.Shrink(shrink), s.MinWidth(0)).Children(func() {
		if maker != "" {
			brandTint(maker, 14, pnSub)
		}
		for _, shade := range shades {
			entry(shade)
		}
	})
}

// legendGaps are the spaces within the models of one maker, and from a colour
// to its name. With every colour in use they are smaller, which leaves the names
// the room that the icon of the title takes.
func legendGaps(colours int) (apart, beside float32) {
	if colours >= maxChartShades-1 {
		return 7, 4
	}
	return 9, 6
}

func (l modelLegend) drawEntry(shade modelShade, beside float32) {
	entry, row, name := l.entry(shade), "", shade.name()
	if len(shade.models) == 1 && l.hasRow(shade.models[0]) {
		row = shade.models[0]
	}
	el := pnSwatchName(shade.tone, name).Style(s.Height(pnLegendTall), s.Gap(beside), s.Radius(pnRadius), s.Margin(0, -pnLegendBleed), s.Padding(0, pnLegendBleed)).Label(name)
	l.tip(shade).over(el)
	pnTap(el, func() { l.page.isolate(entry, row) }).Style(pnTouch(pnCard)).OnHover(func(in bool) {
		if in {
			l.page.lit.Set(entry)
		} else if l.page.lit.Peek() == entry {
			l.page.lit.Set(legendEntry{})
		}
	})
}

// name is short beside the logo of the maker, and counts the models that share
// the colour.
func (m modelShade) name() string {
	switch more := len(m.models) - 1; {
	case m.maker == "" && more > 0:
		return Say("其他", "Other")
	case more > 0:
		return shortModel(m.models[0]) + fmt.Sprintf(" +%d", more)
	}
	return shortModel(m.models[0])
}

// drawPicked is what is picked, over the whole line, so that a second click
// where the first one was brings all back. The keyboard finds it where the
// colour was too.
func (l modelLegend) drawPicked(lit []modelShade) {
	at := max(slices.IndexFunc(l.shades, func(shade modelShade) bool { return slices.Contains(shade.models, lit[0].models[0]) }), 0)
	for range at {
		pnFocus.skip()
	}
	line := ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(pnLegendTall), s.Align(s.Center), s.Gap(16), s.Radius(pnRadius), s.Margin(0, -pnLegendBleed), s.Padding(0, pnLegendBleed))
	pnTap(line, l.page.all).Style(pnTouch(pnCard)).Label(Say("显示全部模型", "Show all models")).Tooltip(Say("点按显示全部模型", "Click to show all models")).Children(func() {
		if len(lit) > pnNamedWhole {
			pnPickedNames(lit)
			return
		}
		for _, shade := range lit {
			pnPickedName(shade.wholeName(), shade)
			if l.figures != nil {
				l.figures(shade)
			}
		}
	})
	for range pnLegendRoom - at - 1 {
		pnFocus.skip()
	}
}

// wholeName names every model of a colour.
func (m modelShade) wholeName() string {
	if len(m.models) == 1 {
		return m.models[0]
	}
	names := make([]string, len(m.models))
	for i, model := range m.models {
		names[i] = shortModel(model)
	}
	return strings.Join(names, " + ")
}

// pnPickedNames are the short names of many models, by maker as in the legend of
// all, and how many more there are than a legend has room for.
func pnPickedNames(lit []modelShade) {
	var makers []string
	for _, shade := range lit {
		if !slices.Contains(makers, shade.maker) {
			makers = append(makers, shade.maker)
		}
	}
	lit = slices.Clone(lit)
	slices.SortStableFunc(lit, func(a, b modelShade) int { return slices.Index(makers, a.maker) - slices.Index(makers, b.maker) })
	named := lit[:min(len(lit), maxChartShades)]
	pnShadeNames(named, func(shade modelShade, beside float32) { pnSwatchName(shade.tone, shade.name()).Style(s.Gap(beside)) })
	if more := len(lit) - len(named); more > 0 {
		pnText(fmt.Sprintf("+%d", more), 12, pnMute).Style(s.Shrink(0))
	}
}

func pnPickedName(name string, shade modelShade) {
	ui.Row().Style(s.Align(s.Center), s.Gap(9), s.Shrink(1), s.MinWidth(0)).Children(func() {
		brandTint(modelLogo(shade.models[0], ""), 14, pnSub)
		ui.Box().Style(s.Width(pnSwatch), s.Height(pnSwatch), s.Shrink(0), s.Radius(1), s.Background(shade.tone))
		pnText(name, 12, pnSub).Style(pnFit)
	})
}

func pnSwatchName(tone s.Color, name string) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Shrink(1), s.MinWidth(0)).Children(func() {
		ui.Box().Style(s.Width(pnSwatch), s.Height(pnSwatch), s.Shrink(0), s.Radius(1), s.Background(tone))
		pnText(name, 12, pnMute).Style(pnFit)
	})
}

func pnLegendFigure(name, value, note string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Shrink(0)).Children(func() {
		if name != "" {
			pnText(name, 12, pnMute)
		}
		pnDigitsText(value, 12, pnInk, s.Medium)
		if note != "" {
			pnDigitsText(note, 12, pnMute, s.Regular)
		}
	})
}
