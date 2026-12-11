# internal/apiknowledge/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/apiknowledge/`**: A vendor's knowledge for an API catalog (#2880): the archive (manifest.yaml, pages/<slug>.md, automations/<name>.star, recordings/<run id>.rec) read under the apigateway.catalog_fetch.knowledge limits, each item checked (invisible runes removed; held when it names an unregistered tool or holds a credential or a stored secret value), compared with what serves and applied or held for Accept/Discard; vendor pages are portal_knowledge_pages rows with vendor_catalog, vendor templates and libraries (lib:<catalog>/<name>@<version>, immutable per version) are vendor_automations; the one-replica loop (advisory lock 4713210406) records a catalog that lost its last trusted connection and tells channels and the owners of automations loading its libraries. The URL is stored in clear, masked on read, scrubbed from every error and never audited
