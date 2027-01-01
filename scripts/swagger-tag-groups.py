#!/usr/bin/env python3
"""Post-process the generated swagger spec for the two readers that render it.

Injects the landing-page introduction, the security-scheme descriptions, the
tag descriptions and x-tagGroups. All four are prose about the API rather than
facts swag can read off a handler, and the introduction in particular is far
too long to live in a Go comment, so it is authored in
internal/apidocs/introduction.md and read from there (#1750).
"""

import json
import re
import sys
from pathlib import Path

TAG_DESCRIPTIONS = {
    "User": (
        "Current user identity, roles, persona, and available tools."
    ),
    "Sites": (
        "Static sites and browser pages the platform serves on hostnames of their own: the hostnames "
        "the deployment's ingress needs and the certificate that covers them."
    ),
    "Applications": (
        "Applications built on the platform: one record naming an application database schema "
        "with its migrations, managed scripts (an endpoint or a form is its script's binding), "
        "webhook sources and portal assets, released together as a pinned set. While a part "
        "belongs to a released application its release's version is the one that runs and is "
        "served. Everyone signed in reads; the owner and administrators edit; administrators "
        "release, roll back, export and import."
    ),
    "Approvals": (
        "The Approvals queue: a request for an administrator's decision. A form is served to "
        "callers with no session only at a version an administrator approved; its owner files "
        "the request, and administrators decide every request, their own included."
    ),
    "Activity": (
        "Personal analytics for the authenticated user's tool usage. "
        "Timeseries, breakdowns, and summary statistics scoped to the calling user."
    ),
    "Assets": (
        "AI-generated assets — dashboards, reports, visualizations, and data exports. "
        "Supports HTML, JSX, SVG, Markdown, and CSV content types with versioning, "
        "thumbnails, and sharing."
    ),
    "Collections": (
        "Curated groups of assets organized into ordered sections with markdown descriptions. "
        "Collections support sharing via public links and user-level permissions."
    ),
    "Knowledge": (
        "Domain knowledge captured during AI sessions. Insights go through an admin review "
        "workflow before being written back to the data catalog. Includes insight statistics "
        "and governance lifecycle tracking."
    ),
    "Memory": (
        "Persistent memory records accumulated across sessions — corrections, preferences, "
        "business context, and data quality observations. Backed by PostgreSQL with pgvector "
        "for semantic search."
    ),
    "Prompts": (
        "Reusable prompt templates with argument placeholders. Users manage personal prompts "
        "and browse available global, persona, and system prompts."
    ),
    "Resources": (
        "Human-uploaded reference materials — SQL templates, runbooks, checklists, and brand "
        "assets. Scoped by visibility (global, persona, user) and accessible to AI agents "
        "via the MCP resources protocol."
    ),
    "Shares": (
        "Asset and collection sharing via public links (token-based, time-limited) "
        "and user shares (email-based with viewer/editor permissions)."
    ),
    "API Keys": (
        "The API keys a person issues for their own account. A key authenticates as its "
        "owner and carries the roles they hold, so a client that speaks only bearer tokens "
        "reaches the platform as the same identity their signed-in session does. A key "
        "value is readable once, at creation."
    ),
    "Attributes": (
        "The groups of attributes an administrator defines, the values projects, sites, "
        "applications and other items hold, and finding work by a value. A value kept for "
        "managers is absent for anyone who does not manage the item."
    ),
    "Audit": (
        "Platform-wide audit log of every tool call. Paginated event queries with filtering, "
        "aggregate statistics, performance percentiles, enrichment metrics, and discovery "
        "pattern analytics."
    ),
    "Auth Keys": (
        "API key management for programmatic access. Create, list, and revoke keys with "
        "role assignment and expiration. Keys from the config file are read-only."
    ),
    "Config": (
        "Platform configuration management. Read the active config, export as YAML, "
        "and manage per-key database overrides for whitelisted settings with hot-reload."
    ),
    "Connections": (
        "Toolkit connection management for Trino, S3, API, GraphQL and MCP backends. "
        "View file-configured connections, create database-managed instances, and inspect "
        "connection details."
    ),
    "Personas": (
        "Role-based access control profiles that determine which tools and connections "
        "a user can access. Each persona defines allow/deny patterns, context overrides, "
        "and priority-based role mapping."
    ),
    "Calls": (
        "The data-access calls the platform recorded: every query and API invocation "
        "with the purpose stated for it, what it addressed, and an outcome derived from "
        "what was later built from it. A satisfied record can be promoted, which turns a "
        "query into a catalog Query entity and an API call into a saved example on its "
        "endpoint."
    ),
    "Sessions": (
        "Sessions read back from the audit log. A session is not a stored row: it is "
        "every tool call sharing one session id, so the list reaches as far back as "
        "audit retention. One session opens onto the assets and insights it produced "
        "and the ordered record of its calls, each with the purpose the agent stated."
    ),
    "Undo": (
        "Taking back a change. The answer to a change that can be undone carries an undo id, "
        "which only the person who made the change can use, once, within 10 minutes."
    ),
    "Endpoints": (
        "Every endpoint binding on the deployment, a managed script answering HTTP "
        "under /endpoints/{name}, with its script and owner, its access and limits, "
        "and over a day or a week the requests it answered by status class, their "
        "duration, its failures and callers, and the requests it refused before its "
        "handler ran. An endpoint is turned on, off and edited through its script's "
        "endpoint routes."
    ),
    "Scripts": (
        "Managed-script review and approval. Browse scripts and their version history, "
        "read a version alongside the capabilities and connections its source reaches "
        "for, and approve a version — which binds the capability grant it executes "
        "under and is the only thing that makes a script executable."
    ),
    "OAuth clients": (
        "The programs that sign people in through the platform's OAuth server: "
        "register one, change its name and redirect URIs, give it a new secret, "
        "and revoke it. A secret is answered once and stored as a hash."
    ),
    "Secrets": (
        "Stored secrets a request references by placeholder: {{secret:<name>}} in an "
        "api_invoke_endpoint or api_export request's body, query_params, path_params or "
        "headers is filled in as the gateway sends it and redacted from the response. "
        "Each secret names the connections it may be sent through and, optionally, the "
        "personas that may use it. Values are write-only."
    ),
    "Integrations": (
        "Operations only a deployment's environment knows how to do, handed to a script "
        "an administrator chooses: Site routing first, which hands the script every "
        "hostname the platform serves for sites and applications. List each operation "
        "with its script, its last run and each item's status, list the scripts that "
        "define its function, choose or clear its script, and retry it now."
    ),
    "Catalog": (
        "The platform catalog's scan of every connection: how often it runs, the catalogs, "
        "schemas and operations each connection keeps out of the catalog, each connection's "
        "last scan, and a request to scan now."
    ),
    "Webhooks": (
        "Inbound webhook sources: the addresses external systems post events to at "
        "/hooks/{source}. Create, change, rotate the secret of, and delete a source, and "
        "read its status: request counts by outcome, when it last received an event, "
        "compaction progress, and its recently rejected requests. Secrets are write-only."
    ),
    "Storage": (
        "Storage capacity: every store the platform writes to (the database, the "
        "SeaweedFS cluster, each bucket, each replica's webhook spool volume), used and "
        "free, its growth over 7 and 30 days and when it would fill, a store's history, "
        "and the buckets, reconcile and tables behind them. Its settings are under Settings."
    ),
    "System": (
        "Platform identity, version, runtime feature availability, registered tools, "
        "and toolkit connections."
    ),
    "Tools": (
        "Tool schema introspection and interactive execution. Browse JSON schemas for all "
        "registered tools and execute tool calls with parameter validation."
    ),
    "Data Catalog": (
        "The platform catalog behind the portal: find and browse datasets, read a dataset "
        "with its columns, curation, lineage and history, edit and roll back its curation, "
        "and manage the glossary, tags, domains and data products."
    ),
    "Tables": (
        "Query-engine tables registered against a managed resource or a portal asset, so a "
        "file's contents can be queried through the platform's SQL surface."
    ),
    "Gateway": (
        "The API gateway data plane: call a configured upstream connection over REST, "
        "enveloped or streamed. This is what a non-MCP client (NiFi, Airflow, curl) uses "
        "in place of the api_invoke_endpoint tool."
    ),
    "APIs": (
        "The caller's view of the API catalogs: browse the connections this identity may "
        "reach, read an operation's parameters and schemas, and copy the gateway call."
    ),
    "API Catalogs": (
        "Administration of the OpenAPI documents behind API connections. Register a spec "
        "inline, by URL, or by upload, refresh it, and manage its embedding jobs."
    ),
    "Portal": (
        "Portal surfaces that are not asset content: navigation, search, and the pages "
        "the web UI is assembled from."
    ),
    "Portal Assets": (
        "Asset operations served to the portal UI: references, attachments, versions, and "
        "the managed resources an asset's content points at."
    ),
    "Feedback": (
        "Review threads on assets and knowledge: comments, activity, worklists, sign-off, "
        "and capturing a thread's conclusion as an insight."
    ),
    "Inbox": (
        "What is waiting on the signed-in person: approvals, access requests, feedback, "
        "mentions, validations and insights, one list newest first, each with its source's record."
    ),
    "Live updates": (
        "One open stream per page that says what changed for the signed-in "
        "person, so that the page shows it without being loaded again."
    ),
    "Notifications": (
        "Email notification preferences, delivery history, and per-user unsubscribe. "
        "Mail-server settings live under Settings."
    ),
    "Settings": (
        "Deployment settings an administrator edits at runtime: the mail server and the "
        "review-queue alert thresholds."
    ),
    "Platform feedback": (
        "What agents reported the platform could not do for them, posted with manage_feedback "
        "topic=platform: each post with its reports, its status and its deliveries to the "
        "channels Admin > Settings > Platform feedback names."
    ),
    "Users": (
        "The directory of known people, keyed by email. Administrative counterpart to the "
        "single-identity User tag."
    ),
    "People": (
        "Who a person is and what they hold: the personas assigned to them in the platform or "
        "given by their identity provider roles, No access, the addresses that sign in as them "
        "and which is primary, their access and which persona grants it, and how a person "
        "whose roles grant several personas is resolved. The signed-in person's own addresses "
        "and where their notifications go are here too."
    ),
    "Access requests": (
        "A signed-in person asking an item's owner for access to an asset, collection or "
        "prompt they cannot open, the owner's answer, and how long a request waits."
    ),
    "Projects": (
        "A team's place for a piece of work: its team and roles, its brief and knowledge "
        "pages, its linked work by kind, the secrets that work uses, its timeline, related "
        "projects and sub-projects."
    ),
    "Chats": (
        "The signed-in person's chats: the chat of each project they can open and their direct "
        "chats, with the messages, threads, reactions and files of each, what is new in them, "
        "and what each is alerted about."
    ),
    "Logbooks": (
        "What people record on a project, an epic or a work item in the logbooks an administrator "
        "defines, such as time or expenses: the entries and what they add up to, what is used "
        "of a budget, the days that are closed, and the reports over them with their CSV."
    ),
    "Library": (
        "A person's way back to their work: the assets and collections they opened and "
        "starred, and the trash, unused assets and possible duplicates an owner tidies from."
    ),
    "Views": (
        "Saved views: a named set of asset filters, run for the person opening it, shared "
        "with a person, a persona or everyone signed in as viewer or editor."
    ),
    "External users": (
        "Accounts for people outside the organization under an external persona, signed in "
        "by an emailed one-time link, and how long their session and links last."
    ),
}

TAG_GROUPS = [
    {
        "name": "User API",
        "tags": [
            "User",
            "Access requests",
            "Activity",
            "Applications",
            "Approvals",
            "API Keys",
            "APIs",
            "Assets",
            "Attributes",
            "Chats",
            "Collections",
            "Data Catalog",
            "Feedback",
            "Gateway",
            "Inbox",
            "Knowledge",
            "Library",
            "Live updates",
            "Logbooks",
            "Memory",
            "Portal",
            "Portal Assets",
            "Projects",
            "Prompts",
            "Resources",
            "Shares",
            "Tables",
            "Undo",
            "Views",
        ],
    },
    {
        "name": "Admin API",
        "tags": [
            "Sites",
            "API Catalogs",
            "Audit",
            "Auth Keys",
            "Calls",
            "Catalog",
            "Config",
            "Connections",
            "Endpoints",
            "External users",
            "Integrations",
            "Notifications",
            "OAuth clients",
            "People",
            "Personas",
            "Platform feedback",
            "Scripts",
            "Secrets",
            "Sessions",
            "Settings",
            "Storage",
            "System",
            "Tools",
            "Users",
            "Webhooks",
        ],
    },
]


SECURITY_DESCRIPTIONS = {
    "ApiKeyAuth": (
        "A platform API key, sent as `X-API-Key: <key>`.\n\n"
        "An administrator issues one in the portal under Admin > Keys "
        "(`/portal/admin/keys`), choosing the roles it carries. The value is "
        "returned once, at creation, and by no route afterwards. Keys declared "
        "in the deployment's configuration file are read-only.\n\n"
        "Hold an API key when the caller is a script, a scheduled job, or an "
        "integration with no person behind it."
    ),
    "BearerAuth": (
        "A JWT, sent as `Authorization: Bearer <jwt>`.\n\n"
        "Either an access token from the OIDC provider this deployment signs "
        "in against, or one the platform's own OAuth 2.1 authorization server "
        "issued to an MCP client.\n\n"
        "Hold a bearer token when the call acts as a person, so the roles, the "
        "persona and the audit trail are that person's."
    ),
}


def read_intro(apidocs: Path) -> str:
    """Return the landing-page markdown, or the empty string when absent.

    ReDoc splits info.description on its top-level headings and gives each one
    a navigation entry, so this file is a section of the reference rather than
    a paragraph in front of it.
    """
    intro = apidocs / "introduction.md"
    if not intro.exists():
        print(f"  {intro}: absent, leaving info.description as generated")
        return ""
    return intro.read_text().strip()


def yaml_block(text: str, indent: str) -> str:
    """Render text as a YAML literal block scalar at the given indent.

    `|-` keeps every newline and drops the trailing one, which is what makes a
    markdown document survive the round trip: a folded scalar would join the
    lines and destroy its headings and fenced code.
    """
    lines = [f"{indent}  {ln}".rstrip() for ln in text.split("\n")]
    return f"{indent}description: |-\n" + "\n".join(lines) + "\n"



def build_tags_array() -> list[dict]:
    return [{"name": name, "description": desc} for name, desc in TAG_DESCRIPTIONS.items()]


def patch_json(path: Path, intro: str) -> None:
    spec = json.loads(path.read_text())
    if intro:
        spec["info"]["description"] = intro
    for name, desc in SECURITY_DESCRIPTIONS.items():
        if name in spec.get("securityDefinitions", {}):
            spec["securityDefinitions"][name]["description"] = desc
    spec["tags"] = build_tags_array()
    spec["x-tagGroups"] = TAG_GROUPS
    path.write_text(json.dumps(spec, indent=4) + "\n")


def replace_yaml_info_description(text: str, intro: str) -> str:
    """Swap the info block's one-line description for the introduction.

    swag emits it as a wrapped plain scalar, so the replacement consumes the
    `description:` line and every continuation line indented under it.
    """
    lines = text.split("\n")
    out, i, in_info = [], 0, False
    while i < len(lines):
        line = lines[i]
        if line == "info:":
            in_info = True
        elif in_info and line and not line.startswith(" "):
            in_info = False
        if in_info and line.startswith("  description:"):
            i += 1
            while i < len(lines) and lines[i].startswith("    "):
                i += 1
            out.append(yaml_block(intro, "  ").rstrip("\n"))
            continue
        out.append(line)
        i += 1
    return "\n".join(out)


def add_yaml_security_descriptions(text: str) -> str:
    """Give each securityDefinitions entry its description.

    The search starts at `securityDefinitions:` rather than at the top of the
    file, because a definition under `definitions:` shares the indent a scheme
    is written at and would be patched instead.
    """
    block = text.find("\nsecurityDefinitions:\n")
    if block == -1:
        print("  swagger.yaml: no securityDefinitions block, skipping")
        return text
    head, tail = text[:block], text[block:]
    for name, desc in SECURITY_DESCRIPTIONS.items():
        anchor = f"\n  {name}:\n"
        if anchor in tail:
            tail = tail.replace(anchor, anchor + yaml_block(desc, "    "), 1)
    return head + tail


def patch_yaml(path: Path, intro: str) -> None:
    text = path.read_text()
    if intro:
        text = replace_yaml_info_description(text, intro)
    text = add_yaml_security_descriptions(text)
    # Build tags block
    tags_block = "\ntags:\n"
    for name, desc in TAG_DESCRIPTIONS.items():
        tags_block += f'  - name: "{name}"\n'
        tags_block += f'    description: "{desc}"\n'
    # Build x-tagGroups block
    groups_block = "\nx-tagGroups:\n"
    for group in TAG_GROUPS:
        groups_block += f'  - name: "{group["name"]}"\n'
        groups_block += "    tags:\n"
        for tag in group["tags"]:
            groups_block += f'      - "{tag}"\n'
    path.write_text(text.rstrip() + "\n" + tags_block + groups_block)


def patch_docs_go(path: Path, intro: str) -> None:
    content = path.read_text()
    if '"securityDefinitions"' not in content:
        print("  docs.go: securityDefinitions not found, skipping")
        return
    # The scheme descriptions are NOT injected here, and that is a property of
    # the file rather than an omission: docTemplate is a Go backtick raw string,
    # and both descriptions carry markdown code spans, which end it. docs.go is
    # also not what any reader is served -- serveSwaggerSpec writes
    # internal/apidocs/swagger.json, for the escaping reason recorded there --
    # so the document that renders carries them and this template does not.
    tags_json = json.dumps(build_tags_array())
    tag_groups_json = json.dumps(TAG_GROUPS)
    insertion = f',"tags":{tags_json},"x-tagGroups":{tag_groups_json}'
    # The Go template is a backtick raw string: const docTemplate = `{...}`
    # Find the closing `}` + backtick that ends the template. The newline is
    # part of the marker because the template ends the line: SwaggerInfo's
    # Description below it is a single-line Go string literal, and any markdown
    # code span closing on a brace -- `{connection}` is one -- puts the shorter
    # two-character marker inside it (#1750).
    marker = "}`\n"
    idx = content.rfind(marker)
    if idx == -1:
        print("  docs.go: could not find template end, skipping")
        return
    content = content[:idx] + insertion + content[idx:]

    # Only now the Description, which sits AFTER the template: rewriting it
    # first is what put a `}` + backtick in front of the real template end.
    # It is a Go interpreted string literal, so json.dumps produces a form Go
    # reads identically; the template renders it through {{escape .Description}}.
    if intro:
        content = re.sub(
            r'(\n\tDescription:\s+)"(?:[^"\\]|\\.)*"',
            lambda m: m.group(1) + json.dumps(intro, ensure_ascii=False),
            content,
            count=1,
        )
    path.write_text(content)


def main() -> None:
    if len(sys.argv) < 2:
        print("Usage: swagger-tag-groups.py <apidocs-dir>")
        sys.exit(1)

    apidocs = Path(sys.argv[1])
    intro = read_intro(apidocs)

    json_path = apidocs / "swagger.json"
    if json_path.exists():
        patch_json(json_path, intro)
        print(f"  Patched {json_path}")

    yaml_path = apidocs / "swagger.yaml"
    if yaml_path.exists():
        patch_yaml(yaml_path, intro)
        print(f"  Patched {yaml_path}")

    docs_path = apidocs / "docs.go"
    if docs_path.exists():
        patch_docs_go(docs_path, intro)
        print(f"  Patched {docs_path}")


if __name__ == "__main__":
    main()
