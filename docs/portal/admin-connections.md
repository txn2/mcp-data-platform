---
description: Connections and API catalogs in the admin portal.
---

# Connections and Catalogs

Where a deployment's downstream systems are declared, and the OpenAPI catalogs its API connections resolve against.

## Connections

A connection links the portal to a database, files, an API or another MCP server. **Connections** is one of the administration pages. It lists every connection with its state, its address and the projects it belongs to. Connections that need attention come first.

![Connections](../images/screenshots/light/admin-admin-connections-light.webp#only-light)![Connections](../images/screenshots/dark/admin-admin-connections-dark.webp#only-dark)

**Needs attention** shows only those. The filters are the type, the status, the project and the [attributes](attributes.md); the search looks through names, descriptions, addresses and projects. The search, the filters and the order are in the address of the page, so a list can be linked.

| Status | What it means |
|--------|---------------|
| Working | The last call or test was successful. |
| Unknown | No call and no test yet. |
| Value missing | A [stored secret](#a-connection-waiting-for-a-secrets-value) it uses has no value. |
| Not responding, Key or password rejected | The last call or test failed. The reason is shown under the status. |
| Sign-in required, Sign-in not renewed | Someone has to [sign in](#signing-in), or the sign-in service had a problem. |
| No schema | A GraphQL connection without [a schema](#graphql-connections-the-schema). |
| Needs attention | An application database that responds, but whose last health check found a value above its alert limit. See its **Health** page. |
| No API description | An API connection without a catalog (#2271). Calls by method and path work; `api_discover` and search find none of its operations. |

### The page of a connection

Each part has its own address, `/portal/admin/connections/<kind>/<name>/<part>`.

![One connection](../images/screenshots/light/admin-admin-connection-light.webp#only-light)![One connection](../images/screenshots/dark/admin-admin-connection-dark.webp#only-dark)

- **Overview**: the status, **Test**, what uses it (automations, endpoints, prompts and handlers), and **About**: its description, address, projects, and who added it. The test sends one request and changes nothing. If it fails, the page says whether the URL, the certificate, the sign-in or the permissions are the cause, and what to do.
- **Sign-in**: for a connection that a user signs in to. See [Signing in](#signing-in).
- **Operations** (API) and **Tools** (MCP): what it can do.
- **Schema** (GraphQL): see [below](#graphql-connections-the-schema).
- **Enrichment rules** (MCP): see [below](#enrichment-rules).
- **Handlers**: the policies, transforms and watches on its calls, and **Test a call**. See [Handlers on calls](../scripts/call-handlers.md).
- **Settings**: every setting. A secret is shown as **Set, hidden**. **Call logging** says whether request data is logged; see [Keep call arguments](../server/api-gateway.md#keep-call-arguments).

An application database has **Health**, **Migrations**, **Maintenance** and **Console** in addition; see [Application databases](../server/appdb.md).

A connection that the configuration file declares can be tested and read here. It cannot be changed or deleted: the page says so, and the API refuses both with `409`. Change the file instead.

An address of an earlier version, `/portal/admin/connections?kind=api&name=shop`, opens the page of that connection.

### Adding and changing a connection

**Add connection** asks what to connect, and lists what each type needs.

![What to connect](../images/screenshots/light/admin-admin-connection-create-light.webp#only-light)![What to connect](../images/screenshots/dark/admin-admin-connection-create-dark.webp#only-dark)

The form then has the settings of that kind, in the words the other system uses for them, with a sentence on where to find each. **Test** tests the values on the page without saving them. The type and the name of a connection cannot be changed later.

![Changing a connection](../images/screenshots/light/admin-admin-connection-edit-light.webp#only-light)![Changing a connection](../images/screenshots/dark/admin-admin-connection-edit-dark.webp#only-dark)

A stored secret is never shown. **Replace** enters another one. When the connection would send it somewhere else, it is asked for again: at another host or port, with one more host, or with less protection on the way, such as an unchecked certificate. Another path at the same host does not ask. The API has the same rule and answers `400` with the `fields` to enter again. Instead of entering a secret, a [stored secret](../server/api-gateway.md#a-secret-in-a-connections-configuration) can be chosen.

If someone else saved the connection in the meantime, the page shows what they changed, and you choose which values to keep.

A save removes spaces and line breaks around a value from the fields where they can never be part of it (#2467): addresses, identifiers and claims, rights, and lengths of time. A secret, a sign-in body, a header value and a certificate are stored as sent. The admin API (`PUT /api/v1/admin/connection-instances/{kind}/{name}`) does the same.

### A connection waiting for a secret's value

A credential field can name a stored secret as `{{secret:<name>}}`, and the secret can be created before anybody has its value (#3199). Until it is entered, the status of the connection is **Value missing**, in the list and on its page, where **Enter the value** opens the secret. Calls through the connection are rejected, and it cannot be tested.

On **Secrets**, the view **No value** lists these secrets. A waiting secret's page shows each connection that may use the value, the address it sends it to and whether it is waiting for it. Check them, enter the value and select **Save value**. The connection then works without further changes. See [A secret whose value comes later](../server/api-gateway.md#a-secret-whose-value-comes-later).

### MCP gateway connections

A connection of type **MCP** offers the tools of another server as `<connection>__<tool>`, for example `vendor__list_contacts`. **Tools** lists them. **Refresh** loads the tools again after the server changed them, and says which were added and which were removed.

With **Authentication** set to **OAuth (user sign-in)**, the portal is registered as a client of the other system in one of two ways (#3249):

- **Automatic**: when you save, the portal finds the sign-in service of the server from its URL and registers itself.
- **Manual**: you enter a client ID and a secret.

If a server does not support automatic registration, saving fails and nothing is stored. Register the portal with the provider and choose **Manual**. If the sign-in service no longer accepts the registration, **Register again** on the **Sign-in** tab creates a new one, and someone has to sign in again.

### Signing in

A connection with **OAuth (user sign-in)** works after someone signed in once. **Sign in** on its page opens the sign-in page of the other system in this tab, and comes back. In [Plexara Desktop](../server/desktop-app.md) it opens in your browser, and this page shows the result. The address to register there is shown in the form: `<portal>/api/v1/admin/oauth/callback`, where the host is `portal.public_base_url` when the deployment sets it and otherwise the address the request arrived at (#2466).

The portal keeps the tokens encrypted and renews them by itself. **Sign-in** shows who signed in, when it was last renewed, when it expires, and its history of the last 90 days. **Renew now** renews it immediately, and **Sign in again** starts a new sign-in.

![OAuth (user sign-in)](../images/screenshots/light/admin-admin-connection-oauth-light.webp#only-light)![OAuth (user sign-in)](../images/screenshots/dark/admin-admin-connection-oauth-dark.webp#only-dark)

API and GraphQL connections support these methods. MCP connections support the first three and the two with OAuth, without a signing key or a password:

| Authentication | What you need | Setting |
|----------------|---------------|---------|
| None | Nothing. The API can be used without credentials | `auth_mode: none` |
| Token | A token, sent as `Authorization: Bearer` | `bearer` |
| API key | A key sent in a header, or in the address | `api_key` |
| Username and password | A username and a password | `basic` |
| Secret URL | A URL that contains a secret, such as an incoming webhook | `path_secret` |
| OAuth (user sign-in) | A client ID and secret. Someone signs in once | `oauth`, `oauth_grant: authorization_code` |
| OAuth (client credentials) | A client ID and secret, a registered signing key (RFC 7523), or a username and a password (#2689) | `oauth` with `client_credentials`, `jwt_bearer` or `password` |
| Google service account | A JSON key file | `google_service_account_json` |
| Signed token (JWT) | A key that signs short-lived tokens | `signed_jwt` |
| Signed requests (HMAC) | A secret that signs each request | `hmac` |
| AWS | A region, a service, an access key ID and its secret access key | `aws_sigv4` |
| Client certificate | A certificate and its private key | `mtls` |
| Session sign-in | A sign-in URL that returns a temporary token | `session_login` |

Under **More settings** of OAuth, **Access token lifetime** (`oauth_token_lifetime`, #2236) is for a service that does not return how long its tokens are valid; the default is 15 minutes. **Use PKCE** (`oauth_pkce`, #3238) is on; turn it off only for a service that does not support it. An MCP connection always uses PKCE. See [the OAuth keys](../server/api-gateway.md#auth-modes) for every setting.

![More settings of OAuth](../images/screenshots/light/admin-admin-connection-token-lifetime-light.webp#only-light)![More settings of OAuth](../images/screenshots/dark/admin-admin-connection-token-lifetime-dark.webp#only-dark)

**OAuth (client credentials)** with a registered signing key: the portal signs a short token and exchanges it for an access token.

![Signed token (JWT bearer)](../images/screenshots/light/admin-admin-connection-jwt-bearer-light.webp#only-light)![Signed token (JWT bearer)](../images/screenshots/dark/admin-admin-connection-jwt-bearer-dark.webp#only-dark)

**Signed token (JWT)**: the portal signs a token for each call. The issuer or the subject is needed. The audience has to be exactly what the other system expects; empty means the URL of the connection. **Token contents** shows the claims before you save. See [Signed JWT upstreams](../server/signed-jwt-auth.md) for examples.

![Signed token](../images/screenshots/light/admin-admin-connection-signed-jwt-light.webp#only-light)![Signed token](../images/screenshots/dark/admin-admin-connection-signed-jwt-dark.webp#only-dark)

A connection from an earlier version can still hold OAuth settings under names that are no longer used. **Settings** then lists these unused settings, and **Remove them** deletes them. Opening such a connection in the form and saving it does the same.

![Old settings](../images/screenshots/light/admin-admin-connection-oauth-shadowed-light.webp#only-light)![Old settings](../images/screenshots/dark/admin-admin-connection-oauth-shadowed-dark.webp#only-dark)

### Enrichment rules

A rule of an MCP connection adds information to the response of a tool before the assistant gets it: the result of a query, or a definition or a dataset of the catalog. **Enrichment rules** lists the rules, each with the tool, when it applies, what it adds and under which name. A rule can be tested with a sample response before it is saved.

A rule with a query that does more than read does not run. After the upgrade that brought this check, such a rule is off, and is listed first with the reason and **Edit** (#3466).

If a rule fails, a warning is added to the response, and the call still succeeds. See [Gateway toolkit](../server/gateway.md#cross-enrichment-rules) for the rule schema.

### GraphQL connections: the schema

**Schema** lists the operations of a GraphQL connection and says where the schema comes from: read from the API, uploaded, or from a catalog. It is what `graphql_discover` lists and what `graphql_query` checks a query against.

**Reload schema** requests it from the API again. **Upload schema…** takes a file or a text, for an API that does not provide its schema. Before an uploaded schema is applied, the page lists what was added, changed and removed, and which operations are used in the portal.

If the API does not return the schema, the portal continues to use the current one, and the page shows why the last request failed:

![The schema stays in use](../images/screenshots/light/admin-admin-connection-graphql-schema-light.webp#only-light)![The schema stays in use](../images/screenshots/dark/admin-admin-connection-graphql-schema-dark.webp#only-dark)

Without a schema, the page shows the cause, and all queries are rejected:

![No schema](../images/screenshots/light/admin-admin-connection-graphql-no-schema-light.webp#only-light)![No schema](../images/screenshots/dark/admin-admin-connection-graphql-no-schema-dark.webp#only-dark)

See [GraphQL Toolkit](../server/graphql-gateway.md#the-schema) for how the schema is stored, shared across replicas, and identified by its hash.

## API catalogs

API catalogs hold the descriptions of an API: OpenAPI, WSDL or GraphQL documents that connections share. One catalog can back many connections, so one description documents every connection to that provider.

The **API catalogs** page is one of the administration pages, beside Connections. It lists every catalog with its version, its state, how many operations it has and which connections use it. **Not used** shows the ones no connection uses. The page of a catalog has its **Overview**, its **API descriptions** and the **Knowledge** of the provider; its menu copies it to a new version, moves connections to another version, and deletes it (not possible while a connection uses it).

![API catalogs](../images/screenshots/light/admin-admin-api-catalogs-light.webp#only-light)![API catalogs](../images/screenshots/dark/admin-admin-api-catalogs-dark.webp#only-dark)

A description is added by URL, as a file or as text. The page shows whether its operations are indexed for search, and what to do if they are not. A new version from the provider is applied automatically or after a review of the changes.

![Adding an API description](../images/screenshots/light/admin-catalog-spec-modal-light.webp#only-light)![Adding an API description](../images/screenshots/dark/admin-catalog-spec-modal-dark.webp#only-dark)

![Adding an API](../images/screenshots/light/admin-admin-catalog-create-light.webp#only-light)![Adding an API](../images/screenshots/dark/admin-admin-catalog-create-dark.webp#only-dark)

See [API Catalogs](../server/api-catalogs.md) for the full catalog model, ingestion paths, and the embedding job queue.

