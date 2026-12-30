package pages

import (
	"slices"
	"strings"
)

// Subs are the subscriptions that filter the pages, none for all of them. It is
// a sorted list with commas, which no subscription has in its name, so that a
// Selection can be compared: the same picks are equal in whichever order they
// were made.
type Subs string

const subsComma = ","

// List has each of them once, in order.
func (p Subs) List() []string {
	ids := slices.DeleteFunc(strings.Split(string(p), subsComma), func(id string) bool { return id == "" })
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Count is how many of them there are.
func (p Subs) Count() int { return len(p.List()) }

// Any reports that the pages are filtered at all.
func (p Subs) Any() bool { return p.Count() > 0 }

// One is the only subscription that is picked, empty for none and for several.
func (p Subs) One() string {
	if list := p.List(); len(list) == 1 {
		return list[0]
	}
	return ""
}

// Has reports one of them.
func (p Subs) Has(id string) bool { return slices.Contains(p.List(), id) }

// With adds subscriptions. Without any it only puts the list in order.
func (p Subs) With(ids ...string) Subs {
	all := Subs(strings.Join(append(p.List(), ids...), subsComma))
	return Subs(strings.Join(all.List(), subsComma))
}

// Without takes one out, if it is there.
func (p Subs) Without(id string) Subs {
	left := slices.DeleteFunc(p.List(), func(one string) bool { return one == id })
	return Subs(strings.Join(left, subsComma))
}

// Toggle is what a click on a subscription does: it joins the others, or leaves
// them.
func (p Subs) Toggle(id string) Subs {
	if p.Has(id) {
		return p.Without(id)
	}
	return p.With(id)
}

// Names are their names for people.
func (p Subs) Names() string {
	names := p.List()
	for i, id := range names {
		names[i] = SubscriptionName(id)
	}
	return strings.Join(names, Say("、", ", "))
}
