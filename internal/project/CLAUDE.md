# internal/project/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/project/`**: Projects (#2892, #2905): a team's place for one piece of work — the record, team roles (lead/member/viewer, inherited down at most three levels, nearest naming wins, last Lead kept, external personas refused), administrator-defined fields checked by secretscan, related projects, links to work resolved per kind by each kind's own read rule, the brief and project knowledge pages; projecttool/ is manage_project, projecthttp/ the portal and admin routes; internal/httpserver/projectwire assembles them, installs the project knowledge scope and the project Resources folder rule, and resolves each linked kind

**`timeline/`** (#3159): a project's history as one reader is shown it. `projectstore` writes a `project_events` row in the transaction that makes the change; releases, versions and runs are read in place from each kind's own tables. `view` decides first what the reader opens (projectwire's resolver, the kind's own read rule) and every statement joins that set, so a count, a mark and a filter's choice are of checked entries only. A new kind of entry adds a source in `sql.go` and its words in `words.go`, and never a value, a run's input or a file's contents.
