# internal/namesearch/

**`internal/namesearch/`**: The search sources of what people call by a name of its own: projects, sites, applications and collections (#3588). A `Provider` reads its kind for the caller on every search, by the rule the kind's own list uses, so there is no index and nothing to wait for. `internal/httpserver/namewire` gives each its store and its rule; how a name is matched and ranked is `knowledge.NameScore`
