package knowledge

// SourceWork is a project's epics and work items (#3261). Its provider is
// installed with Add by the projects wiring and answers a search that names it
// and a person's own search in the portal (Query.Person): an assistant's plain
// search leaves work out.
const SourceWork = "work"

// Add appends a provider the router does not build itself, such as one an
// internal package assembles. A nil provider, or a second with a name already
// held, is ignored. Not safe for concurrent use with Search; call once at
// wiring time.
func (r *Router) Add(p Provider) {
	if r == nil || p == nil {
		return
	}
	for _, held := range r.providers {
		if held.Name() == p.Name() {
			return
		}
	}
	r.providers = append(r.providers, p)
}
