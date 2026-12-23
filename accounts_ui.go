package main

func accountName(id string, aliases map[string]string) string {
	switch id {
	case "", "unknown":
		return say("未归属", "Unassigned")
	case "multiple":
		return say("多个账号", "Several accounts")
	}
	name := aliases[id]
	if name == "" {
		return pnCut(id, 12)
	}
	for key, other := range aliases {
		if key != id && name == other {
			return pnCut(name, 8) + " · " + pnCut(id, 7)
		}
	}
	return pnCut(name, 16)
}
