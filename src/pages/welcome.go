package pages

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// What the overview shows where nothing has been read yet: which tools it reads,
// what became of each, and a button that looks again.

const (
	welcomeRow    = 30
	welcomeLogo   = 16
	welcomeButton = 32
)

// newcomer reports a computer that shows no usage, no plan and no quota at all. A
// filter or a range without usage is none of that.
func (v *Screen) newcomer() bool {
	used := func(day point) bool { return day.Total > 0 }
	asked := func(state quota.State) bool { return state.Enabled }
	switch {
	case v.Select.Subscription.Any(), v.Total.Requests > 0, slices.ContainsFunc(v.Days, used), slices.ContainsFunc(v.Usage, used):
		return false
	case len(v.Found) > 0, slices.ContainsFunc(v.Quota, asked):
		return false
	}
	return len(v.Windows) == 0 && len(v.Observations) == 0
}

func pnWelcome(v *Screen) {
	lead := Say("还没有读到这台电脑上的用量和额度。", "No usage or quota has been read on this computer yet.")
	if slices.ContainsFunc(v.Profiles, sourceReads) {
		lead = Say("正在读取这台电脑上的记录，用量会陆续显示。", "Reading the records on this computer. Usage shows up as it comes in.")
	}
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(8), s.Padding(10, 0, 0, 0)).Children(func() {
		pnBold(Say("欢迎使用 Tokenbit", "Welcome to Tokenbit"), 19, pnInk, true).Role(ui.RoleHeading)
		pnSpace(2)
		pnText(lead, 13, pnSub)
		pnText(Say("使用下列任一工具后，Tokenbit 会从它留在本机的记录中读出用量。这些文件只读取，不修改。",
			"Work with one of the tools below, and its usage is read from the records it keeps here. No file is changed."), 13, pnMute)
		pnRescan(v)
	})
	pnSpace(pnApart)
	pnPlotTitle("local", Say("支持的工具", "Supported tools"), nil)
	pnSpace(8)
	for _, client := range pnCatalog().Clients {
		pnWelcomeTool(v, client.ID)
	}
	pnSpace(14)
	pnText(Say("发现订阅后，可以在「配置」中开启额度查询。", "Once a plan is found, its quota checks can be turned on in Settings."), 12, pnMute)
}

// pnRescan asks for the same refresh as the button beside the logo, and tells of
// one that runs.
func pnRescan(v *Screen) {
	if v.Refresh == nil && !v.Refreshing {
		return
	}
	ui.Row().Style(s.Padding(10, 0, 0, 0), s.Align(s.Center), s.Gap(12)).Children(func() {
		button := pnTap(ui.Row(), pnSide.refresh)
		button.Style(s.Height(welcomeButton), s.Shrink(0), s.Padding(0, 14), s.Gap(8), s.Align(s.Center), s.Radius(pnRadius), pnTouchOn(pnRaise)).Children(func() {
			glyph("sync", 14, pnIconLit)
			ui.Dynamic(func() {
				label := Say("重新扫描", "Scan again")
				if pnRefreshing.Get() {
					label = Say("正在扫描…", "Scanning…")
				}
				pnText(label, 13, pnInk).Style(s.NoWrap(true))
			})
		})
		pnText(Say("有新记录时也会自动显示", "New records also show up by themselves"), 12, pnMute).Style(pnFit)
	})
}

func pnWelcomeTool(v *Screen, client string) {
	found := sourceText(v.Profiles, client)
	ink := pnMute
	if found.warns {
		ink = pnWarn
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(welcomeRow), s.Shrink(0), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Width(pnLeadWidth), s.Shrink(0), s.Align(s.Center), s.Gap(10)).Children(func() {
			brandTint(client, welcomeLogo, pnInk)
			pnText(pnClientName(client), 13, pnInk).Style(pnFit)
		})
		pnText(found.text, 12, ink).Style(pnFit)
	})
}

// sourceReads reports records that are there and have not been read to the end.
// Those that cannot be read, or that are turned off, are waited for in vain.
func sourceReads(one index.Source) bool {
	switch one.Status {
	case "disabled":
		return false
	case "restricted":
		return one.Pending > 0
	}
	return one.Pending > 0 || one.Files > 0 && one.LastSuccess.IsZero()
}

// sourceText says what became of the records of a tool. One that has several
// folders tells of the one that says most.
func sourceText(all []index.Source, client string) configText {
	most, out := -1, configText{text: Say("尚未检查", "Not checked yet")}
	for _, one := range all {
		if one.Client != client {
			continue
		}
		if rank, text := sourceState(one); rank > most {
			most, out = rank, text
		}
	}
	return out
}

func sourceState(one index.Source) (rank int, text configText) {
	const (
		absent = iota
		off
		bare
		read
		reading
		barred
	)
	switch {
	case one.Status == "restricted":
		return barred, configText{text: Say("有记录无法读取", "Some records cannot be read"), warns: true}
	case one.Status == "disabled":
		return off, configText{text: Say("已停用", "Turned off")}
	case sourceReads(one):
		return reading, configText{text: Say("正在读取…", "Reading…")}
	case one.Files > 0:
		return read, configText{text: Say("已读取，暂无用量", "Read, no usage yet")}
	case one.Status == "not_found":
		return absent, configText{text: Say("本机没有记录", "No records on this computer")}
	}
	return bare, configText{text: Say("已找到文件夹，暂无记录", "Folder found, no records yet")}
}
