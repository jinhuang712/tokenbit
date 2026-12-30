package index

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func TestAConsentIsForOneAdapterAsItIs(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	src := acmeSource()
	on := QuotaAction{Source: src, Enable: true, Grant: grantOf(reg)}
	grant, code := db.consents().to(on)
	if grant == "" || code != "" || grant != grantOf(reg) {
		t.Fatal(grant, code)
	}
	want := func(what, code string) {
		t.Helper()
		if _, got := db.granted(src, grant); got != code {
			t.Fatalf("%s: %q, want %q", what, got, code)
		}
	}
	want("as it is", "")
	turnOff(t, db, `"ext.acme.app"`)
	want("its client is off", codeInactive)
	turnOff(t, db, "")
	want("its client is on again", "")
	if _, err := adapter.DisableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	want("it is off", quota.AdapterDisabled)
	if _, code := db.consents().to(on); code != quota.AdapterDisabled {
		t.Fatal("one can agree to an adapter that is off", code)
	}
	if _, err := adapter.EnableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	want("it is on again", quota.AdapterDisabled)
	if _, err := adapter.RemoveAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	want("it is gone", quota.AdapterRemoved)
	writeProfileFixture(t, filepath.Join(db.dir, adapter.RegistryFile), "{")
	if _, got := db.granted(src, grant); got == "" || quota.Revokes(got) {
		t.Fatal("a registry that nobody can read ends no consent, and lets nothing run:", got)
	}
}

func TestNobodyAgreesToAChangedAdapter(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	on := QuotaAction{Source: acmeSource(), Enable: true, Grant: grantOf(reg)}
	program(t, reg.Entrypoint[0], []byte("something else"))
	if grant, code := db.consents().to(on); grant != "" || code != quota.AdapterChanged {
		t.Fatal(grant, code)
	}
	if err := os.Remove(reg.Entrypoint[0]); err != nil {
		t.Fatal(err)
	}
	if _, code := db.consents().to(on); code != quota.AdapterChanged {
		t.Fatal(code)
	}
}

func TestAnAdapterWithoutQuotasIsNotAsked(t *testing.T) {
	db := database(t)
	register(t, db, "plain")
	registerAble(t, db, "files", adapter.CapQuotaLocal)
	registerAble(t, db, "both", adapter.CapQuotaLocal, adapter.CapQuotaActive)
	view := db.registered()
	for id, want := range map[string][2]string{
		"plain": {"", quota.AdapterCannot}, "files": {adapter.CapQuotaLocal, ""}, "both": {adapter.CapQuotaActive, ""}, "nobody": {"", quota.AdapterRemoved},
	} {
		if got := [2]string{view.asks(id), view.blocks(id)}; got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

// installFilesOnly adds the synthetic adapter without its way to a service.
func (d *extDesk) installFilesOnly() {
	d.t.Helper()
	name := filepath.Join(d.bundle, adapter.ManifestFile)
	whole := fileOf(d.t, name)
	var m map[string]any
	if err := json.Unmarshal(whole, &m); err != nil {
		d.t.Fatal(err)
	}
	m["capabilities"] = []string{adapter.CapDiscover, adapter.CapUsage, adapter.CapQuotaLocal}
	delete(m, "network")
	delete(m, "env_allow")
	less, err := json.Marshal(m)
	if err != nil {
		d.t.Fatal(err)
	}
	writeProfileFixture(d.t, name, string(less))
	d.install()
	writeProfileFixture(d.t, name, string(whole))
}

// The page still shows an adapter that only reads files when its owner turns the
// check on. Another one has taken its place by then, which would go online for the
// very same login. Nobody has agreed to that.
func TestAStaleSwitchLetsNobodyGoOnline(t *testing.T) {
	d := newExtDesk(t, "")
	d.installFilesOnly()
	d.run()
	d.waitOffer()
	shown := d.offer(synthIDE)
	if !shown.LocalOnly || shown.Grant == "" {
		t.Fatalf("%+v", shown)
	}
	d.must(adapter.RemoveAdapter(d.db.dir, "synth"))
	d.install()
	eventually(t, "the other adapter", func() bool {
		all := d.desktop().QuotaOffers
		return len(all) == 1 && all[0].Available && !all[0].LocalOnly
	})
	d.waitOffer()
	now := d.offer(synthIDE)
	if now.Source() != shown.Source() || now.Grant == shown.Grant {
		t.Fatalf("it offers something else, which tests nothing: %+v", now)
	}
	files, nobody := now, now // the right adapter in the wrong way, and one that nobody has seen
	files.LocalOnly, nobody.Grant = true, ""
	for what, stale := range map[string]QuotaOfferView{"another adapter": shown, "only for files": files, "nobody saw it": nobody} {
		for _, press := range []func(QuotaAction){func(a QuotaAction) { d.db.SwitchQuota(a) }, func(a QuotaAction) { d.actions <- a }} {
			before := revisionOf(t, d.db)
			press(stale.TurnOn())
			eventually(t, "the answer to "+what, func() bool { return revisionOf(t, d.db) > before })
			d.refresh()
			all, err := d.db.bindings(t.Context())
			if err != nil || len(all) != 1 || all[0].Enabled || all[0].Grant != "" || all[0].Code != quota.AdapterReplaced {
				t.Fatalf("%s: %+v %v", what, all, err)
			}
		}
	}
	if n := d.knocks.Load(); n != 0 {
		t.Fatal("somebody was asked online", n, "times")
	}
	d.turnOn(synthIDE) // as the page shows it now
	if n := d.knocks.Load(); n != 1 {
		t.Fatal(n)
	}
}
