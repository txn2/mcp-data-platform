# internal/site/sitebranch/

**`internal/site/sitebranch/`**: Branches of a site (#2893): starting a site from another one's files, comparing the two as the original stands now (files the original changed since, pages it serves that the branch neither has nor redirects), releasing a branch into its original's dev, and closing it. Works through sitesvc's exported surface and sitestore's `branches.go`; the state of a branch is enforced in the store, in the transaction of every release and every move.
