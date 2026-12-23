package pages

import (
	"embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed icons
var logos embed.FS
var icons = map[string]*ui.SVG{}

// glyph draws a line icon of icons/ui in color c, size DIPs square.
func glyph(name string, size float32, c s.Color) {
	svgIcon("ui/"+name, size, c)
}

// svgIcon draws a file of icons, parsed once. A missing file keeps its room.
func svgIcon(name string, size float32, c s.Color) ui.Element {
	svg, ok := icons[name]
	if !ok {
		data, err := logos.ReadFile("icons/" + name + ".svg")
		if err == nil {
			svg, err = ui.ParseSVG(data)
		}
		if err != nil {
			svg = nil
		}
		icons[name] = svg
	}
	if svg == nil {
		return ui.Box().Style(s.Width(size), s.Height(size), s.Shrink(0))
	}
	return ui.Icon(svg).Style(s.Width(size), s.Height(size), s.Shrink(0), s.TextColor(c))
}

// logoName is the logo file of a client or a model's vendor.
func logoName(client string) string {
	switch client {
	case "claude-desktop":
		return "claude"
	case "codex", "chatgpt":
		return "openai"
	case "antigravity-cli", "google-ai-ultra":
		return "antigravity"
	case "opencode-go":
		return "opencode"
	}
	return client
}

// brandTint draws a client's logo in c. Claude keeps its orange, the only
// logo here that has a color of its own.
func brandTint(client string, size float32, c s.Color) ui.Element {
	name := logoName(client)
	if name == "claude" {
		c = pnClaude
	}
	return svgIcon(name, size, c)
}
