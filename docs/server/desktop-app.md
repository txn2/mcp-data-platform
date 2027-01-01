---
title: Desktop App
description: Plexara Desktop keeps the portal open in its own window. How to turn it on, what the identity provider needs, how long a sign-in lasts, and the contract between the app and the platform.
---

# Desktop App

Plexara Desktop is an app for macOS, Windows and Linux. It keeps the portal open in its own window, shows how much is unread, and alerts a person when something new arrives. Someone who works with several deployments has one tab for each.

The app is off until a deployment turns it on (#3720).

## Turning it on

```yaml
portal:
  public_base_url: "https://data.example.com"
  desktop:
    enabled: true
    name: "ACME"          # optional, the name of the tab

auth:
  oidc:
    enabled: true
  browser_session:
    enabled: true
  desktop_session:        # optional, these are the defaults
    idle: 720h
    max: 2160h
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `portal.desktop.enabled` | bool | `false` | Whether people may use the app with this deployment |
| `portal.desktop.name` | string | `portal.brand_name`, then `portal.title` | The name of the deployment's tab in the app, at most 60 characters |
| `auth.desktop_session.idle` | duration | `720h` (30 days) | A sign-in ends when the app was not used for this long |
| `auth.desktop_session.max` | duration | `2160h` (90 days) | A sign-in ends after this long in any case |

It needs `auth.oidc.enabled`, `auth.browser_session.enabled`, `database.dsn` and `portal.public_base_url`. The platform does not start when one of them is missing, and names it.

Set `ENCRYPTION_KEY` as well. The platform asks the identity provider about a person at each renewal with a refresh token, and keeps that token only encrypted. Without a key it keeps none, and a sign-in of the app ends after `auth.browser_session.ttl` (8 hours), like one in a browser.

The setup page is `/portal/desktop`. It opens without a sign-in, so its address can go into an invitation. It offers the download for the reader's computer and a link that adds this deployment to the app. The link names `portal.public_base_url`, whatever address the page was opened at.

With `enabled: false`, the page says that the app is turned off, nobody can sign in with it, and computers that are signed in are signed out.

## What the identity provider needs

Nothing has to be registered. The app uses the platform's own client and the callback address that is there already, `<portal.public_base_url>/portal/auth/callback`.

For a sign-in to last longer than a browser's, the provider must give the platform a refresh token. The platform asks for the scope `offline_access`, in addition to `auth.oidc.scopes` and only for the app. A provider that refuses it is asked once more without it. That sign-in then lasts `auth.browser_session.ttl`, and the log says so.

### Keycloak

Tried with Keycloak 26.7.

- **Client scope.** `offline_access` is an optional client scope of the platform's client. Keycloak gives it to each new client. A client without it answers `invalid_scope`.
- **Realm role.** Each person needs the realm role `offline_access`. It is part of a realm's default roles. A person without it is refused with `not_allowed`, and gets the shorter sign-in.
- **Session times.** Realm settings, Sessions: **Offline Session Idle** is 30 days by default. When it is shorter than `auth.desktop_session.idle`, it decides.
- **Refresh token rotation.** **Revoke Refresh Token** may be on. The platform uses each token once, also when two replicas get a renewal at the same moment.

A computer that is removed or signed out leaves its offline session at Keycloak, until that session's own time ends. The platform has deleted the token and nobody else has it. It does not revoke the token, since in Keycloak that ends the person's session in the browser too.

## How a sign-in works

```mermaid
sequenceDiagram
  participant App as Plexara Desktop
  participant Browser as The person's browser
  participant Platform
  participant IdP as Identity provider
  App->>Browser: opens /portal/auth/desktop
  Browser->>Platform: state, challenge, name of the computer
  Platform->>IdP: sign-in
  IdP->>Platform: callback
  Platform->>Browser: "Sign in to Plexara Desktop as Ana?"
  Browser->>Platform: Continue
  Browser->>App: plexara://auth with a code
  App->>Platform: code and verifier
  Platform->>App: session cookie and renewal credential
  loop every 10 minutes
    App->>Platform: renewal credential
    Platform->>IdP: refresh token
    Platform->>App: new cookie and new credential
  end
```

The sign-in in the browser leaves the browser as it was. Whoever is signed in to the portal there stays signed in, also when somebody else signs in for the app.

A session cookie of the app lasts 15 minutes. At each renewal the platform reads the person at the provider again:

| What happens | What the app gets |
|---|---|
| Roles change at the provider | They apply after the next renewal |
| The person is disabled at the provider | The sign-in ends at the next renewal |
| The provider does not answer | The sign-in goes on until `auth.browser_session.ttl` after its last answer, and then ends |
| Somebody removes the computer | Its renewal is refused at once, and its cookie within 30 seconds |
| The person signs out in the app | This computer is signed out. The browser stays signed in, at the portal and at the provider |

People see and remove their computers in **Settings**, under **Desktop app**. An administrator does it on the person's page in **Admin > Users**, and each removal is in the audit log. **No access** for a person ends what the app can do at once, as in a browser.

## The contract, version 1

The app and the platform agree on what follows. A later version adds to it and changes nothing in it. `GET /api/v1/admin/public/branding` names the version, without a sign-in:

```json
{ "portal_title": "ACME Portal", "desktop": { "version": 1, "enabled": true, "name": "ACME", "url": "https://data.example.com" } }
```

### Links

| Link | When |
|---|---|
| `plexara://connect?v=1&url=<origin>&name=<name>` | On the setup page. Adds a deployment to the app |
| `plexara://auth?v=1&url=<origin>&state=<state>&code=<code>` | After **Continue** in the browser. `url` is the origin of `portal.public_base_url`, and `state` is the app's own |

### Routes

The app opens the first one in the browser and calls the others itself.

| Route | Request | Answer |
|---|---|---|
| `GET /portal/auth/desktop` | `state`, `code_challenge` (S256 of the verifier, base64url), `device` (the computer's name), and `account=other` to choose another account | Leads to the identity provider |
| `POST /portal/auth/desktop/session` | `{"code", "verifier"}` | `{"credential"}` and the session cookie |
| `POST /portal/auth/desktop/renew` | `{"credential"}` | `{"credential"}` and the session cookie |
| `POST /portal/auth/desktop/end` | `{"credential"}` | 204. The computer is signed out |
| `GET /portal/auth/logout` | The app's session cookie | 204. The computer is signed out. With a browser's cookie it leads to the provider, as before |

The three `POST` routes take `Content-Type: application/json` and the header `X-Plexara-Desktop: 1`. A request with an `Origin` that is not the platform's own is refused.

| Status | Meaning |
|---|---|
| 401 | Refused. The app forgets the credential, and the person signs in again |
| 403, 415 | The header is missing, the origin is another one, or the body is not JSON |
| 429, 503 | Not now. The credential is still good. `Retry-After` says how many seconds to wait |

A code works once, for 60 seconds. A wrong verifier uses it up.

### Renewal credentials

- Each renewal gives a new credential.
- The credential before it works until the new one is used. A computer that lost an answer, or slept through it, renews with the credential it has. Within 60 seconds this gives a second good credential beside the first, for two renewals at the same moment. After that it replaces the first.
- Any older credential ends the sign-in of the computer. Somebody else has used it.

The second rule differs from what #3720 first asked for, which was 60 seconds and no more.

### `window.plexaraDesktop`

The app gives this object to the portal's page, and an ordinary browser has none. The portal is the same in both without it.

```ts
interface PlexaraDesktop {
  readonly version: number;                          // 1
  renewSession: () => Promise<boolean>;              // a new cookie, or false when this computer is signed out
  signIn: () => void;                                // the sign-in, in the person's own browser
  setUnread: (count: number) => void;                // the number on the tab, 0 takes it away
  notify: (alert: { id: string; title: string; body: string; path: string }) => void;
  onOpen: (callback: (path: string) => void) => void; // the path of a notification that was clicked
}
```

- When a request is answered 401, the portal calls `renewSession` once and sends the request again. Requests that are refused at the same moment share one call.
- **Sign in** calls `signIn`, where a browser opens the provider's page.
- A connection that signs in at an outside service opens that service in the browser. The portal stays on the connection's page and shows the result when it is there.

## When something does not work

| What a person sees | What to check |
|---|---|
| The setup page says the app is turned off | `portal.desktop.enabled`, `auth.oidc.enabled` and `auth.browser_session.enabled` |
| They sign in again every 8 hours | `ENCRYPTION_KEY` is set. The provider gives a refresh token for `offline_access`: see [Keycloak](#keycloak). The log line `desktop app: a computer was signed in` has `asks_provider=false` when there was none |
| The browser asks to open the app and nothing happens | The app is installed, and was opened once |
| "This sign-in is no longer valid" | More than 15 minutes passed before **Continue**, or it was already used |
