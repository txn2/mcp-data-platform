# internal/project/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/project/`**: Projects (#2892, #2905): a team's place for one piece of work — the record, team roles (lead/member/viewer, inherited down at most three levels, nearest naming wins, last Lead kept, external personas refused), administrator-defined fields checked by secretscan, related projects, links to work resolved per kind by each kind's own read rule, the brief and project knowledge pages; projecttool/ is manage_project, projecthttp/ the portal and admin routes; internal/httpserver/projectwire assembles them, installs the project knowledge scope and the project Resources folder rule, and resolves each linked kind
