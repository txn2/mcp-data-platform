---
description: Connections and API catalogs in the admin portal.
---

# Connections and Catalogs

Where a deployment's downstream systems are declared, and the OpenAPI catalogs its API connections resolve against.

## Connections

A connection links the portal to a database, files, an API or another MCP server. **Connections** is one of the administration pages. It lists every connection with its state, its address and the projects it belongs to. The ones somebody has to act on come first.

![Connections](../images/screenshots/light/admin-admin-connections-light.webp#only-light)![Connections](../images/screenshots/dark/admin-admin-connections-dark.webp#only-dark)

**Need attention** shows only those. The filters are the kind, the state, the project and the [attributes](attributes.md); the search looks through names, descriptions, addresses and projects. The search, the filters and the order are in the address of the page, so a list can be linked.

| State | What it means |
|-------|---------------|
| Works | It answered the last time it was used or tested. |
| Not known | No call and no test yet. |
| Waiting for a value | A [stored secret](#a-connection-waiting-for-a-secrets-value) it uses has no value. |
| Does not answer, Refused the key or password | The last call or test failed. The reason stands under the state. |
| Not signed in yet, Sign in again, Sign-in was not renewed | Somebody has to [sign in](#signing-in), or the sign-in service had a problem. |
| No schema | A GraphQL connection without [a schema](#graphql-connections-the-schema). |
| Needs attention | An application database that answers, and whose last health check found a number past its alert limit. Its **Health** page names it. |
| No API description | An API connection without a catalog (#2271). Calls by method and path work; `api_discover` and search find none of its operations. |

### The page of a connection

Each part has its own address, `/portal/admin/connections/<kind>/<name>/<part>`.

![One connection](../images/screenshots/light/admin-admin-connection-light.webp#only-light)![One connection](../images/screenshots/dark/admin-admin-connection-dark.webp#only-dark)

- **Overview**: whether it works, **Test it**, what uses it (automations, endpoints, prompts and handlers), and **About**: its description, address, projects, and who added it. The test sends one request and changes nothing. When it fails, the page says whether the address, the certificate, the sign-in or the rights are wrong, and what to do.
- **Sign-in**: for a connection somebody signs in to. See [Signing in](#signing-in).
- **Operations** (API) and **Tools** (MCP): what it can do.
- **Schema** (GraphQL): see [below](#graphql-connections-the-schema).
- **Enrichment rules** (MCP): see [below](#enrichment-rules).
- **Handlers**: the policies, transforms and watches on its calls, and **Test a call**. See [Handlers on calls](../scripts/call-handlers.md).
- **Settings**: every setting in words. A secret reads **Set, not shown**. **What the call records keep** says whether the records keep what was sent; see [Keep call arguments](../server/api-gateway.md#keep-call-arguments).

An application database has **Health**, **Migrations**, **Maintenance** and **Console** in addition; see [Application databases](../server/appdb.md).

A connection that the configuration file declares can be tested and read here. It cannot be changed or deleted: the page says so, and the API refuses both with `409`. Change the file instead.

An address of an earlier version, `/portal/admin/connections?kind=api&name=shop`, opens the page of that connection.

### Adding and changing a connection

**Add a connection** asks what to connect, and says what each kind needs.

![What to connect](../images/screenshots/light/admin-admin-connection-create-light.webp#only-light)![What to connect](../images/screenshots/dark/admin-admin-connection-create-dark.webp#only-dark)

The form then has the settings of that kind, in the words the other system uses for them, with a sentence on where to find each. **Check** tries what is on the page without saving it. The kind and the name of a connection cannot be changed later.

![Changing a connection](../images/screenshots/light/admin-admin-connection-edit-light.webp#only-light)![Changing a connection](../images/screenshots/dark/admin-admin-connection-edit-dark.webp#only-dark)

A stored secret is never shown. **Replace** enters another one. When the connection would send it somewhere else, it is asked for again: at another host or port, with one more host, or with less protection on the way, such as an unchecked certificate. Another path at the same host does not ask. The API has the same rule and answers `400` with the `fields` to enter again. Instead of entering a secret, a [stored secret](../server/api-gateway.md#a-secret-in-a-connections-configuration) can be chosen.

When somebody else saved the connection meanwhile, the page shows what they changed and asks whose values go on.

A save removes spaces and line breaks around a value from the fields where they can never be part of it (#2467): addresses, identifiers and claims, rights, and lengths of time. A secret, a sign-in body, a header value and a certificate are stored as sent. The admin API (`PUT /api/v1/admin/connection-instances/{kind}/{name}`) does the same.

### A connection waiting for a secret's value

A credential field can name a stored secret as `{{secret:<name>}}`, and the secret can be created before anybody has its value (#3199). Until it is entered the connection reads **Waiting for a value**, in the list and on its page, where **Enter the value** opens the secret. Calls through the connection are refused, and it cannot be tested.

On **Secrets**, the view **Need a value** lists the secrets still waiting. A waiting secret's page shows each connection that may use the value, the address it sends it to and whether it is waiting for it. Check them, type the value and choose **Save value**: the connection works from then on, with nothing else to change. See [A secret whose value comes later](../server/api-gateway.md#a-secret-whose-value-comes-later).

### MCP gateway connections

A connection of kind **MCP** offers the tools of another server as `<connection>__<tool>`, for example `vendor__list_contacts`. **Tools** lists them. **Read them again** asks the server for its tools after it changed them, and says which are new and which are gone.

With **Signs in with** set to **OAuth, a person signs in**, the app at the other system is known in one of two ways (#3249):

- **The portal registers itself**: there is nothing to copy. When you save, the portal finds the sign-in of the server from its address.
- **I registered it myself**: you have a client ID and a secret.

A server that does not register clients by itself refuses the first way when you save, and nothing is stored. Register the portal with the vendor and choose the second. When the sign-in service does not know the portal any more, **Register again** on the **Sign-in** part makes a new registration, and somebody has to sign in again.

### Signing in

A connection with **OAuth, a person signs in** works after somebody signed in once. **Sign in** on its page opens the sign-in page of the other system in this tab, and comes back. The address to register there is shown in the form: `<portal>/api/v1/admin/oauth/callback`, where the host is `portal.public_base_url` when the deployment sets it and otherwise the address the request arrived at (#2466).

The portal keeps the tokens encrypted and renews them by itself. **Sign-in** says who signed in, when it was last renewed, when it ends, and what happened in the last 90 days. **Renew now** renews it at once, and **Sign in again** starts anew.

![OAuth, a person signs in](../images/screenshots/light/admin-admin-connection-oauth-light.webp#only-light)![OAuth, a person signs in](../images/screenshots/dark/admin-admin-connection-oauth-dark.webp#only-dark)

API and GraphQL connections sign in in one of these ways. MCP connections have the first three and the two with OAuth, without a signing key or a password:

| Signs in with | What the other system gives | Setting |
|---------------|-----------------------------|---------|
| No sign-in | It answers everybody | `auth_mode: none` |
| Token | A token sent as `Authorization: Bearer` | `bearer` |
| API key | A key sent in a header, or in the address | `api_key` |
| User and password | A user name and a password | `basic` |
| Secret address | An address with a secret in it, such as an incoming webhook | `path_secret` |
| OAuth, a person signs in | A client ID and secret, and a page where someone signs in once | `oauth`, `oauth_grant: authorization_code` |
| OAuth, without a person | A client ID and secret, a registered signing key (RFC 7523), or only a user and a password (#2689) | `oauth` with `client_credentials`, `jwt_bearer` or `password` |
| Google service account | A key file in JSON | `google_service_account_json` |
| Signed token (JWT) | A key to sign short tokens with | `signed_jwt` |
| Signed requests (HMAC) | A secret that each request is signed with | `hmac` |
| Client certificate | A certificate and its private key | `mtls` |
| Sign in for a session | An address that gives a token for some time | `session_login` |

Under **More settings** of OAuth, **An access token works for** (`oauth_token_lifetime`, #2236) is for a service that does not say how long its tokens work; without it, 15 minutes are used. **Protect the sign-in with PKCE** (`oauth_pkce`, #3238) is on; turn it off only for a service that refuses it. An MCP connection always uses PKCE. See [the OAuth keys](../server/api-gateway.md#auth-modes) for every setting.

![More settings of OAuth](../images/screenshots/light/admin-admin-connection-token-lifetime-light.webp#only-light)![More settings of OAuth](../images/screenshots/dark/admin-admin-connection-token-lifetime-dark.webp#only-dark)

**OAuth, without a person** with a registered signing key: the portal signs a short token and exchanges it for an access token.

![A registered signing key](../images/screenshots/light/admin-admin-connection-jwt-bearer-light.webp#only-light)![A registered signing key](../images/screenshots/dark/admin-admin-connection-jwt-bearer-dark.webp#only-dark)

**Signed token (JWT)**: the portal signs a token for each call. The issuer or the subject is needed. The audience has to be exactly what the other system expects; empty means the address of the connection. **What a token says** shows the claims before you save. See [Signed JWT upstreams](../server/signed-jwt-auth.md) for examples.

![Signed token](../images/screenshots/light/admin-admin-connection-signed-jwt-light.webp#only-light)![Signed token](../images/screenshots/dark/admin-admin-connection-signed-jwt-dark.webp#only-dark)

A connection from an earlier version can still hold OAuth settings under names that nothing reads. **Settings** then says how many old settings are stored and which, and **Remove them** deletes them. Opening such a connection in the form and saving it does the same.

![Old settings](../images/screenshots/light/admin-admin-connection-oauth-shadowed-light.webp#only-light)![Old settings](../images/screenshots/dark/admin-admin-connection-oauth-shadowed-dark.webp#only-dark)

### Enrichment rules

A rule of an MCP connection looks something up when a tool answers, and adds it to the answer before the assistant gets it: the result of a query, or a definition or a dataset of the catalog. **Enrichment rules** lists the rules, each with the tool, when it applies, what it adds and the name it adds it under. A rule is tried on a sample answer before it is saved.

A rule with a query that does more than read does not run. After the upgrade that brought this check, such a rule is off, and stands first in the list with the reason and **Correct it** (#3466).

A rule that fails adds a warning to the answer and never fails the call. See [Gateway toolkit](../server/gateway.md#cross-enrichment-rules) for the rule schema.

### GraphQL connections: the schema

**Schema** lists the operations of a GraphQL connection and says where the schema comes from: read from the API, uploaded, or from a catalog. It is what `graphql_discover` lists and what `graphql_query` checks a query against.

**Read it again** asks the API. **Upload a schema** takes a file or a text, for an API that does not give its schema. Before an upload is used, the page says what is new, changed and gone, and which operations something in the portal uses.

When the API refuses to give the schema, the one the portal has stays in use, and the page says why the last read failed:

![The schema stays in use](../images/screenshots/light/admin-admin-connection-graphql-schema-light.webp#only-light)![The schema stays in use](../images/screenshots/dark/admin-admin-connection-graphql-schema-dark.webp#only-dark)

Without any schema, the page names the cause, and every query is refused until there is one:

![No schema](../images/screenshots/light/admin-admin-connection-graphql-no-schema-light.webp#only-light)![No schema](../images/screenshots/dark/admin-admin-connection-graphql-no-schema-dark.webp#only-dark)

See [GraphQL Toolkit](../server/graphql-gateway.md#the-schema) for how the schema is stored, shared across replicas, and identified by its hash.

## API catalogs

API catalogs hold the descriptions of an API: OpenAPI, WSDL or GraphQL documents that connections share. One catalog can back many connections, so one description documents every connection to that vendor.

The **API catalogs** page is one of the administration pages, beside Connections. It lists every catalog with its version, its state, how many operations it has and which connections use it. **Not used** shows the ones no connection uses. The page of a catalog has its **Overview**, its **API descriptions** and the **Knowledge** of the vendor; its menu copies it to a new version, moves connections to another version, and deletes it (refused while a connection uses it).

![API catalogs](../images/screenshots/light/admin-admin-api-catalogs-light.webp#only-light)![API catalogs](../images/screenshots/dark/admin-admin-api-catalogs-dark.webp#only-dark)

A description is added by web address, as a file or as text. The page says whether its operations can be found by meaning yet, and what to do when they cannot. A new version from the vendor is used at once or waits for a decision, with what changed in it.

![Adding an API description](../images/screenshots/light/admin-catalog-spec-modal-light.webp#only-light)![Adding an API description](../images/screenshots/dark/admin-catalog-spec-modal-dark.webp#only-dark)

![Adding an API](../images/screenshots/light/admin-admin-catalog-create-light.webp#only-light)![Adding an API](../images/screenshots/dark/admin-admin-catalog-create-dark.webp#only-dark)

See [API Catalogs](../server/api-catalogs.md) for the full catalog model, ingestion paths, and the embedding job queue.

