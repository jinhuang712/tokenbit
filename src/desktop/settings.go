package desktop

import (
	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
)

// settings binds the configuration page to the local settings file, the quota
// checks and the macOS login item.
type settings struct {
	dir     string
	login   loginItem
	unsaved string // what the last change of a setting ran into
}

// apply gives the configuration page the settings of now, which the index
// only gets with its next scan, and the ways to change them. switchQuota takes
// all that one press on a switch asks for, and never drops one.
func (cfg *settings) apply(v *pages.Screen, report index.Report, acts *actions, switchQuota func(...index.QuotaAction)) {
	v.Settings, v.GoKeys = report.Settings, pages.GoKeys()
	if now, err := meter.ReadPreferences(cfg.dir); err == nil {
		v.Settings = now
	}
	if cfg.unsaved != "" {
		v.Broken = cfg.unsaved
	}
	bindQuota(v, acts, switchQuota)
	v.SaveNotices = func(change func(*meter.Notices)) {
		acts.push(func() bool {
			cfg.unsaved = ""
			if meter.SaveNotices(cfg.dir, change) != nil {
				cfg.unsaved = pages.Say("保存失败，请检查 Tokenbit 的设置文件", "Not saved. Check the settings file of Tokenbit.")
			}
			return true
		})
	}
	if cfg.login.on == nil {
		return
	}
	v.AtLogin = cfg.login.on()
	v.SetAtLogin = func(on bool) {
		acts.push(func() bool {
			cfg.unsaved = ""
			if cfg.login.set(on) != nil {
				cfg.unsaved = pages.Say("修改失败，请在系统设置的「登录项」中更改", "Not changed. Change it in System Settings, under Login Items.")
			}
			return true
		})
	}
}

func bindQuota(v *pages.Screen, acts *actions, switchQuota func(...index.QuotaAction)) {
	v.QuotaAction = func(press ...index.QuotaAction) {
		switchQuota(press...)
		acts.push(func() bool { return false }) // the query runner reports when it took the change
	}
}
