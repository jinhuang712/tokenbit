package adapter

import (
	"testing"
)

// Outside, a profile and an account go by a digest. The adapter is asked with
// the names that it gave.
func TestTheNamesOfAnAdapterStayInMemory(t *testing.T) {
	a := NewExecAdapter(RegisteredAdapter{ID: "acme", Manifest: acmeManifest()})
	profile, account := a.clean.profile(private), a.clean.account(private)
	if a.called("profile", profile) != profile || a.called("account", account) != account {
		t.Fatal("a name that nobody gave")
	}
	a.remember(DiscoveryResult{
		Profiles: []ProfileDiscovery{{Client: "ext.acme.app", Profile: "plain"}},
		Offers:   []QuotaOffer{{Client: "ext.acme.app", Subscription: "ext.acme.pro", Profile: private, Account: private}},
	})
	if a.called("profile", profile) != private || a.called("account", account) != private || a.called("profile", "plain") != "plain" {
		t.Fatal(a.stands)
	}
	if a.local("ext.acme.app") != "app" || a.local("opencode") != "opencode" {
		t.Fatal(a.local("ext.acme.app"))
	}
}
