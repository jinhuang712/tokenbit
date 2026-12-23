package meter

// Notices are the notifications that the desktop may show.
type Notices struct {
	RunOut  bool // a quota may run out before it resets
	Credits bool // chances to reset a quota expire soon
}

// Notices reads both switches. Settings from before they were two follow the
// one they had.
func (p Preferences) Notices() Notices {
	n := Notices{RunOut: p.Notifications, Credits: p.Notifications}
	if p.CreditNotifications != nil {
		n.Credits = *p.CreditNotifications
	}
	return n
}

// SaveNotices changes what is shown from now on. The file always gets both,
// so that neither follows the other afterwards.
func SaveNotices(dir string, change func(*Notices)) error {
	return editPreferences(dir, func(p *Preferences) error {
		n := p.Notices()
		change(&n)
		p.Notifications, p.CreditNotifications = n.RunOut, &n.Credits
		return nil
	})
}
