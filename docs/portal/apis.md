---
description: Finding an operation of a connected service, reading what it takes and answers, copying a request for it, trying it, and the read routes behind the page.
---

# APIs

The platform indexes the operations of every OpenAPI spec in an [API catalog](../server/api-catalogs.md), and an agent reaches them two ways: `api_discover` for a connection's operations and, with `operation_id`, one operation's parameters and shapes, and relevance hits from `search`. **APIs** is the same index for a person.

The two reach it differently, which is worth knowing before comparing a page with a tool result: the browser lists a connection's operations in full, while `api_discover` with a `query` returns what matched it -- the operations containing every token, then at most five neighbors by intent, each with a `score` and a `lexical_match`, and `matched_lexical` / `shown_semantic` saying where the matches ended. A ranked answer is a boundary, not a page of the same list; see [Discovering an operation](../server/api-gateway.md#discovering-an-operation).

## Finding an operation

`/apis` lists what this reader may **call**: the api connections their persona allows, and on each of those, the operations the persona's rules permit. Choose a service, then search its operations by what they do, or open a topic. An operation a rule refuses is absent from the list and from the count, which is the same subtraction `api_discover` applies, through the same route policy. The page and the tool cannot disagree about what a caller reaches.

![The operations of a service](../images/screenshots/light/user-apis-light.webp#only-light)![The operations of a service](../images/screenshots/dark/user-apis-dark.webp#only-dark)

An administrator sees every connection and every operation. What has been loaded, used by a connection or not, is on **Admin > API catalogs**: a catalog's **See its operations** opens the operations of its API descriptions, and `/admin/apis` still opens the same view.

![The operations of a catalog](../images/screenshots/light/admin-admin-apis-light.webp#only-light)![The operations of a catalog](../images/screenshots/dark/admin-admin-apis-dark.webp#only-dark)

## One operation

- the method and the full path, and the name an `api_invoke_endpoint` call would use;
- **What to send**: the values in the path, the query, the headers and the body, each with its type, whether it is needed and what it may be;
- **What comes back**: one entry for each answer, with its fields;
- **Calls that worked here**: requests [promoted from calls that worked](../portal/activity.md#calls);
- **Used by**, for administrators: the automations and prompts that call it.

The operation is in the address, so it can be linked to:

```
/portal/apis?connection=acme-billing&spec=core&op=createCustomer
/portal/admin/apis?catalog=stripe-api-2025-01&spec=core&op=createCustomer
```

## The request

**Request** has a working request to copy: for a program, through the [REST gateway](../server/api-gateway.md#rest-gateway-for-non-mcp-clients), or for an assistant. The address in it is the one you are reading the portal at.

![The request of an operation](../images/screenshots/light/user-apis-call-snippet-light.webp#only-light)![The request of an operation](../images/screenshots/dark/user-apis-call-snippet-dark.webp#only-dark)

A path value stays in braces, because that is the part the caller has to replace. The request names `$MCP_API_KEY` for the key of the caller and never holds a key. The credential of the connection is added by the platform on its way to the service, and is no part of this page.

**Try it** sends the call with your own access and shows the answer. Before a call that can change something, the page says that it changes real data and in which service. It is a call like any other: your persona, the connection's rules and the audit log apply to it.

## The read routes

Both views are read-only and neither returns a spec document.

| Route | Answers |
|-------|---------|
| `GET /api/v1/apis` | the api-kind connections the caller reaches, with the operation count they reach on each |
| `GET /api/v1/apis/{connection}/operations` | that connection's operations, with its upstream root and auth mode |
| `GET /api/v1/apis/{connection}/operations/{operationId}` | one operation's parameters, body and responses |
| `GET /api/v1/admin/api-catalogs/{id}/specs/{spec}/operations` | the operations one stored catalog spec parses to |
| `GET /api/v1/admin/api-catalogs/{id}/specs/{spec}/operations/{operationId}` | one of those operations in full |

A listed connection carries the description its operator wrote, which is the one thing a non-MCP client has to tell two connections apart, and its upstream root in `base_url` beside it. A connection nobody described carries no description rather than its URL (#1764); the description comes from the connection inventory, so this route, `list_connections` and the admin page cannot disagree about it.

The `/api/v1/apis` routes are named outside `/api/v1/portal` because their second reader is not the portal, and they take any credential the portal takes: a session cookie, `Authorization: Bearer <token>`, or `X-API-Key: <key>`. They are mounted with the rest of the portal API, so they are present wherever it is — a deployment with a database, which is also the only kind that can hold a catalog. A caller whose roles map to no persona is refused; one whose persona reaches no api connection gets an empty list rather than a refusal.

An operation id with no declared `operationId` is synthesized as `METHOD path` (`GET /things/{id}`), so it carries a space and slashes. Percent-encode it as one path segment:

```bash
curl -sS -H "X-API-Key: $MCP_API_KEY" \
  "https://platform.example.com/api/v1/apis/acme-billing/operations/GET%20%2Fv1%2Fcustomers"
```

When one operation id is defined by more than one component spec of a catalog, pass `?spec=<name>`; without it the route answers `409` and names the specs to retry against.

## Who may call what

The page shows what the rules of a persona permit. They are changed on the page of the persona, not here.
