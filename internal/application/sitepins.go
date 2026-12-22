package application

// The site parts of an application's pins and environments (#2709).

// CallsLater reports whether p is a site part calling an environment other
// than land, the first; "" lists none.
func CallsLater(p Part, land string) bool {
	if p.Kind != KindSite || land == "" {
		return false
	}
	_, env, ok := ParseSitePartID(p.ID)
	return ok && env != land
}

// CallerOf is the site part whose endpoints run in env, "" for none.
func CallerOf(a *Application, env string) string {
	for _, p := range a.Parts {
		if p.Kind != KindSite {
			continue
		}
		if _, e, ok := ParseSitePartID(p.ID); ok && e == env {
			return p.ID
		}
	}
	return ""
}

// PinsCalling is the pins a move into env applies (#2709): every pin but a
// site part calling another environment. An application listing no
// environments moves every site part, as before environments.
func PinsCalling(a *Application, pins []Pin, env string) []Pin {
	if len(a.Environments) == 0 {
		return pins
	}
	out := make([]Pin, 0, len(pins))
	for _, p := range pins {
		if p.Kind == KindSite {
			if _, e, ok := ParseSitePartID(p.PartID); !ok || e != env {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// PinnedIn is the version each site's part calling env is pinned at, by site.
func PinnedIn(pins []Pin, env string) map[string]int {
	out := map[string]int{}
	for _, p := range pins {
		if name, e, ok := ParseSitePartID(p.PartID); p.Kind == KindSite && ok && e == env {
			out[name] = p.Version
		}
	}
	return out
}
