# internal/site/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/site/`**: Static sites and browser pages (#2517, #2518, #2559): the site/release/domain/grant/job record (siteconfig/ = the `sites:` section and the run-time settings over it), sitestore/ (Postgres), sitetree/ (what a listing or search of a tree answers and the outputs a dry run lists, #2920, with the pages an environment's content makes apart as from_content, never removed, #3094), sitesvc/ (publish, promote, rollback, domains, who may do what, release comparison, background publish and copy), sitetool/ (manage_site), sitegw/ (the Host-routing gateway outside the mux: file serving and cache, an application's page origin and the viewer handoff, the sign-in and per-request access check on a site's own address), sitecrawl/ (the migration crawl), siteenv/ (an environment's status, rename and remove, the new-site name check, a file read for the viewer and the rule that an agent's move of an environment people use waits on a person, #2648; the warning on an application part site's environment the application lacks, #3023), sitestatus/ (the offline and redirect rules), sitetraffic/ (each site's traffic: the per-replica tally, the once-a-minute flush into shared rows and their reads, #2647), siteaddr/ (every hostname the deployment answers on for the ingress rules, with a site domain's role, #2687), siteshared/ (the environments a share to a person's verified email or persona opens, for Home's Sites shared with you, external people included, #2718), sitetypecheck/ (a release type-checked after publish when its _build.json sets typecheck, #2793: the pinned @typescript/typescript-wasip1-wasm compiler run under wazero in a `typecheck-worker` process under a memory limit, dependency types from the lockfile verified by integrity and cached in the portal bucket, one check at a time per replica from site_typechecks, each environment's .tsbuildinfo kept; queued by the publish hook sitesvc calls, and again on request), sitewire/; a site environment's primary domain and its redirect domains (#2687) are siteenv's, answered by sitegw; internal/httpserver/sitehttp mounts it and serves the portal's Sites routes (typecheckhttp/ a release's type checks, #2793), and internal/httpserver/siteportalwire assembles those routes from the platform; sitecache/ (what a replica holds to answer a request with no database or object read, bounded by bytes, #2965), sitewatch/ (the listening connection that says what changed; a connection that stops answering confirms nothing), sitelimit/ (requests worked on and stored files read at once, in all and per site), sitecontent/ (an environment's pages rendered from its content folders in the background, on one replica under advisory lock 4713210407, #2955), siteescape/ (a record's text kept from becoming code on the page it lands in), sitecapture/ (a page drawn as a picture for the person asking, its endpoints refused writes, #2949, at several sizes and to a long page's foot, #3006, #3066; an environment its application signs people in to drawn as the account the person confirmed there, which internal/application/appidentity's capture.go keeps and sitegw proves, #3006; capturehttp/ under sitehttp is its route), sitefolder/ (every text file of a folder in one answer, #2963), sitebranch/ (a separate site started from another one's files, compared with it and released into its dev, #2893; the read-only state of one that ended is enforced by sitestore in the transaction of every release and move; branchhttp/ under sitehttp is its routes); a release exported as a zip filed in the caller's library is sitetool's export.go (#3093), exporthttp/ under sitehttp its portal route

## Configuration: Sites and Pages

Static sites and browser pages on hostnames other than the platform's own (#2517, #2518). `docs/server/sites.md`.

```yaml
sites:
  pages_domain: pages.example.net   # <app>.<domain> and <site>.<domain>; the seed until Admin > Settings > Sites is saved
  dns_instructions: ""              # which DNS record a domain needs, Markdown, at most 4,000 characters (#3045); shown only to people who manage a site and to administrators
  traffic:                          # each site's traffic and latency, recorded by the platform (#2647)
    enabled: true                   # default on
    minute_retention: 24h
    hour_retention: 2160h           # 90 days
  typecheck:                        # type checks a release's _build.json asks for (#2793)
    enabled: true                   # default on; needs the portal bucket
    memory_limit: 0                 # bytes one check's compiler may hold (default a quarter of the container's limit, 512 MiB to 3 GiB, #2828)
    timeout: 5m
    registry: ""                    # default the npm registry
    dir: ""                         # writable directory a check works in; default the temp directory
    compile_cache: false            # keep the compiled compiler (about 177 MiB) in dir between checks; compiling it is minutes at a fractional CPU limit (#2833)
```

An agent's promote, rollback or public domain on an environment other than dev waits on a person (#2643, `internal/site/siteenv`): elicitation, or `APPROVAL_REQUIRED` and a request decided only in the portal, unless an administrator marked the environment `agents_may_promote`.
