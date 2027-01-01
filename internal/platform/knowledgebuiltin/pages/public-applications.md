# A public application, start to finish

mcp:knowledge_page:platform-applications builds a shop whose customers are
platform users: they sign in to the portal, and every order is written from
`mcp.email`. This page builds one for the public: anyone with a browser
browses, fills a cart, pays and is mailed, with no platform account.

**The pages are files; the endpoints do what only a server can.** The storefront is
a static site. Its product pages, listing and sitemap are rendered from a content
folder (mcp:knowledge_page:platform-building-a-website), so they are fast, are
complete in the HTML and need no release when a price changes. Its `prod`
environment is a part of the application, so a script on the page calls the
application's JSON endpoint at `/endpoints/<name>` on the site's own address for
the cart, the checkout and the sign-in, and nothing else.

```mermaid
flowchart LR
  V["Visitor"] -- "www.store.example" --> S["store-web site, prod<br/>product pages, app.js, images"]
  S -- "cart, checkout, sign-in<br/>/endpoints/store-api" --> A["store-api endpoint<br/>JSON, cart cookie"]
  A --> D[("store schema<br/>products, carts,<br/>orders, mails")]
  D --> C["store-catalog<br/>every 5 minutes"] -- "a file per product" --> F["sites/store"] -- "rendered" --> S
  D -- "outbox" --> M["store-mail<br/>per event, and every 10 minutes"]
  M -- "api connection" --> X["mail provider"]
  P["processor"] -- "signed callback" --> W["webhook source<br/>store-payments"] --> Y["store-paid"] --> D
  R["store.example"] -- "301 to www" --> S
```

## What changes when the visitor has no account

On a `public` endpoint `req["caller"]` is `None` and `mcp.email` is empty in
every statement the handler runs, so nothing about the visitor comes from the
platform. A row-level security policy keyed on `mcp.email` matches no row for
them. Who the visitor is, the application keeps itself: a session row whose id
is in an application cookie. Everything a handler reads from the request (the
path, the query, the body, the cookies) is the visitor's to forge, so the
handler checks each value's shape and reads prices and totals from its own
tables, never from the request.

Binding an endpoint that answers people who are not signed in is an
administrator's action. A plain `public` endpoint,
such as `store-api` here, serves the version its binding or the application's
release pins, with no approval. Only a `public` or bot-checked *form* serves
people who are not signed in its administrator-approved version
(`manage_approval`), so a form needs that approval before it opens to them. An
administrator may give it with the binding: read the form's code, then send its
number as `version` with the `auth_mode`.

## People your own identity provider signs in

Some visitors are not anonymous and are not platform users either: a
business's staff who sign in with its own OpenID Connect provider, or its
customers' staff later. An application environment may name that provider,
and the platform then signs them in on the application's own addresses and
hands them to its handlers. They never become platform users: no directory
row, no persona, no portal, no tools.

1. Store the client secret the provider issued under Admin > Secrets with
   `allow_connections: ["application_identity"]`. Only its name is ever sent.
2. Name the provider per environment, each against its own client:
   `manage_application command=set_identity_provider application=store
   environment=dev issuer=https://login.example.com client_id=store-dev
   client_secret={{secret:store-dev-oidc}}`. Register
   `https://<address>/_auth/app/callback` with the provider for every address
   the environment answers on. `scopes`, the claims (`claim_subject`,
   `claim_email`, `claim_name`, `claim_roles`), `require_verified_email`
   (true by default), `session_seconds` (8 hours), `idle_seconds` (1 hour) and
   `signed_out_redirect` are optional. The issuer is reached through the egress
   guard: a provider on the internal network is refused unless an
   administrator lists its range under Admin > Settings > Sites, Private
   address ranges.
3. Open a site environment that is a part of the application to them:
   `manage_site command=set_environment site=store-web environment=prod
   access=application`. Its addresses then send a visitor with no session to
   `/_auth/app/start?return_to=<path>` instead of the platform's sign-in, and
   `/_viewer` answers the signed-in person. `/_auth/app/signout` ends the
   session.
4. Bind the endpoints they call with `auth_mode: "application"`. A handler
   reads `req["caller"]`: `auth_type` `application`, `issuer`, `subject`,
   `email`, `email_verified`, `name` and `claims` (with `roles` when
   `claim_roles` names a claim). It never sees a token. Key your own
   permission table on `issuer` and `subject`, not on the email. A request
   that changes something must come from the site's own address. An endpoint
   another front end calls with an access token from the same provider names
   the audiences it accepts in `token_audiences`; a token from another
   issuer, for another audience or past its expiry is refused, saying which.

Changing who signs people in on an environment only people release into waits in
the portal's Approvals, and an agent's change outside dev always waits there
(`APPROVAL_REQUIRED`). `manage_application command=sessions` lists who is
signed in, and `end_sessions` ends one (`session_id`) or all of an
environment's sessions on every replica at once; the application's page in
the portal does the same. Sessions are kept by the platform and never hold a
token.

## 1. The schema

Create the application and its schema as mcp:knowledge_page:platform-applications
does (`manage_application create name=store`, `add_part kind=schema`), then add
these migrations with `manage_schema add`, `plan` and `apply`:

```sql
CREATE TABLE products (
    slug    text PRIMARY KEY CHECK (slug ~ '^[a-z0-9-]{1,60}$'),
    name    text NOT NULL,
    price   numeric(10,2) NOT NULL CHECK (price >= 0),
    image   text NOT NULL
);

CREATE TABLE carts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    lines       jsonb NOT NULL DEFAULT '[]',
    email       text,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE orders (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    cart_id     uuid NOT NULL REFERENCES carts (id),
    email       text NOT NULL,
    total       numeric(10,2) NOT NULL,
    placed_by   text,
    paid_at     timestamptz,
    placed_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE mails (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    recipient   text NOT NULL,
    subject     text NOT NULL,
    body        text NOT NULL,
    sent_at     timestamptz,
    attempts    integer NOT NULL DEFAULT 0,
    last_error  text,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX mails_unsent ON mails (created_at) WHERE sent_at IS NULL;
```

A cart is the visitor's session: its id is a random UUID the database makes,
which is what the cookie carries, and it holds the email once the visitor gives
one or signs in. Anonymous checkout needs nothing more. `placed_by` is
`mcp.email` at the time of the order: empty for a visitor, a staff member's
address for an order placed through an authenticated endpoint. `sent_at` is
what a mail was sent at, so a mail with none is one still owed.

Then `manage_schema add template=outbox capture=["mails"]`, so each mail
written is an event. No migration names a role: the platform grants the
store's run role `SELECT`, `INSERT`, `UPDATE` and `DELETE` on what these
migrations create, in the schema of each environment it runs in, as on
mcp:knowledge_page:platform-applications. Every statement below names its
table without the schema, because each environment's runs have their own
schema as their search path.

## 2. The JSON API

One endpoint answers the cart, the checkout and the sign-in. Its path ends in a catch-all, so the
handler reads the rest of the path as `req["params"]["route"]` and routes it.
Save it as `store-api`, add it to the application (`manage_application add_part
kind=script`), and bind it:

```
manage_script command=handler_set kind=endpoint endpoint=store-api methods=["GET", "POST"]
  path="/{route...}" auth_mode=public rate_limit=600 ip_rate_limit=60
```

```python
CONNECTION = "orders"
ORIGIN = "https://www.store.example"
SIGN_IN_KEY = "store-sign-in"
UUID = "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"

A_PRODUCT = "SELECT slug FROM products ORDER BY slug LIMIT 1"
NEW_CART = "INSERT INTO carts DEFAULT VALUES RETURNING id"
CART = "SELECT jsonb_array_length(lines) AS items FROM carts WHERE id = CAST(:cart AS uuid)"
ADD_LINE = """
    UPDATE carts SET lines = lines || jsonb_build_array(:slug)
     WHERE id = CAST(:cart AS uuid) AND EXISTS (SELECT 1 FROM products WHERE slug = :slug)
    RETURNING jsonb_array_length(lines) AS items
"""
PLACE = """
    INSERT INTO orders (cart_id, email, total, placed_by)
    SELECT c.id, :email, coalesce(sum(p.price), 0), nullif(current_setting('mcp.email', true), '')
      FROM carts c
      LEFT JOIN LATERAL jsonb_array_elements_text(c.lines) AS l(slug) ON true
      LEFT JOIN products p ON p.slug = l.slug
     WHERE c.id = CAST(:cart AS uuid)
     GROUP BY c.id
    RETURNING id, total, placed_by
"""
QUEUE_MAIL = "INSERT INTO mails (recipient, subject, body) VALUES (:to, :subject, :body)"
ATTACH = "UPDATE carts SET email = :email WHERE id = CAST(:cart AS uuid)"

def answer(body, status = 200, cookies = []):
    """A JSON answer, with the cookies it sets."""
    return {"status": status, "json": body, "cookies": cookies}

def cart_cookie(cart):
    """The cookie that holds the visitor's cart for 30 days."""
    return {"name": "cart", "value": cart, "max_age": 2592000}

def cart_of(req):
    """The visitor's cart id from their cookie, or None when it is absent or not a UUID."""
    cart = req["cookies"].get("cart", "")
    return cart if re.match(UUID, cart) else None

def body_of(req, key):
    """One field of the JSON body as trimmed text, empty when it is absent."""
    return str((req["json"] or {}).get(key, "")).strip()

def cart_items(req, _rest):
    """The visitor's cart, or a product a POST adds to it, making the cart first when they have none."""
    cart = cart_of(req)
    if req["method"] != "POST":
        rows = platform.query(CART, connection = CONNECTION, params = {"cart": cart})["rows"] if cart else []
        return answer({"items": rows[0]["items"] if rows else 0})
    slug = body_of(req, "slug")
    added = []
    if cart:
        added = platform.execute(ADD_LINE, connection = CONNECTION, params = {"cart": cart, "slug": slug})["rows"]
    if not added:
        cart = platform.execute(NEW_CART, connection = CONNECTION)["rows"][0]["id"]
        added = platform.execute(ADD_LINE, connection = CONNECTION, params = {"cart": cart, "slug": slug})["rows"]
    if not added:
        return answer({"error": "no such product"}, 404)
    return answer({"items": added[0]["items"]}, cookies = [cart_cookie(cart)])

def place(cart, email):
    """Writes the order and its confirmation mail in one transaction, and returns the order."""

    def work(tx):
        """Places the order, queues its mail and keeps the address on the cart."""
        order = tx.query(PLACE, params = {"cart": cart, "email": email})["rows"][0]
        body = "Thank you. Order " + str(order["id"]) + " totals " + str(order["total"]) + "."
        tx.execute(QUEUE_MAIL, params = {"to": email, "subject": "Your order", "body": body})
        tx.execute(ATTACH, params = {"cart": cart, "email": email})
        return order

    return platform.transaction(CONNECTION, work)

def check_out(req, _rest):
    """Places the order a POST asks for, from the visitor's cart."""
    cart = cart_of(req)
    email = body_of(req, "email").lower()
    if req["method"] != "POST" or not cart or "@" not in email:
        return answer({"error": "a cart and an email address are needed"}, 400)
    order = place(cart, email)
    return answer({"order": order["id"], "total": order["total"], "caller": req["caller"], "placed_by": order["placed_by"]})

def verify(token):
    """Signs the visitor in with a link's token, which works once."""
    checked = platform.verify_token(token, secret = SIGN_IN_KEY)
    if not checked["ok"]:
        return answer({"error": "this link was used or has expired; ask for a new one"}, 403)
    claims = checked["claims"]
    platform.execute(ATTACH, connection = CONNECTION, params = {"cart": claims["cart"], "email": claims["email"]})
    return answer({"email": claims["email"]}, cookies = [cart_cookie(claims["cart"])])

def sign_in(req, rest):
    """Mails a sign-in link for the address a POST names; signin/verify signs in with the link's token."""
    if req["method"] != "POST":
        return not_found(req, rest)
    if rest == "verify":
        return verify(body_of(req, "token"))
    email = body_of(req, "email").lower()
    if "@" not in email:
        return answer({"error": "an email address is needed"}, 400)
    cart = cart_of(req) or platform.execute(NEW_CART, connection = CONNECTION)["rows"][0]["id"]
    token = platform.mint_token({"email": email, "cart": cart}, 900, secret = SIGN_IN_KEY, single_use = True)
    body = "Open " + ORIGIN + "/signin?token=" + token + " within 15 minutes to sign in."
    platform.execute(QUEUE_MAIL, connection = CONNECTION, params = {"to": email, "subject": "Your sign-in link", "body": body})
    return answer({"sent": True})

def not_found(_req, _rest):
    """What any other path answers."""
    return answer({"error": "not found"}, 404)

ROUTES = {
    "cart": cart_items,
    "checkout": check_out,
    "signin": sign_in,
}

def handle(req):
    """Routes every path under the store's API."""
    first, _, rest = req["params"]["route"].partition("/")
    return ROUTES.get(first, not_found)(req, rest)
```

Draft it with a `main()` that walks one visitor through the API, with a
product in the table; the save's test replays that draft, and the endpoint
never calls `main()`. Until the script is a part of the store, draft it with
`manage_script command=run_draft application=store`, so its unqualified SQL
reads the store's first environment's tables:

```python
def visit(route, method = "GET", body = None, cart = ""):
    """The request the storefront's script sends for route."""
    cookies = {"cart": cart} if cart else {}
    return {"method": method, "params": {"route": route}, "json": body, "cookies": cookies, "caller": None}

def main():
    """Walks one visitor through the API: fill a cart, check out, ask for a sign-in link."""
    slug = platform.query(A_PRODUCT, connection = CONNECTION)["rows"][0]["slug"]
    cart = handle(visit("cart", "POST", {"slug": slug}))["cookies"][0]["value"]
    handle(visit("cart", "POST", {"slug": slug}, cart))
    handle(visit("cart", "GET", None, cart))
    order = handle(visit("checkout", "POST", {"email": "draft@example.com"}, cart))
    handle(visit("checkout", "POST", {"email": "draft@example.com"}))
    handle(visit("signin", "POST", {"email": "draft@example.com"}, cart))
    handle(visit("signin/verify", "POST", {"token": "not-a-token"}))
    handle(visit("signin"))
    handle(visit("nowhere"))
    platform.result({"order": order["json"]["order"]})
```

## 3. The catalog, a file per product

`store-catalog` writes each product's file into a folder the site renders, when the
product changes. Save it, run it once, and give it a schedule (`handler_set
kind=schedule cron="*/5 * * * *" timezone=UTC`):

```python
CONNECTION = "orders"
FOLDER = "sites/store/products"

PRODUCTS = "SELECT slug, name, price, image FROM products ORDER BY slug"

def address(slug):
    """Where a product's file is."""
    return {"scope": "global", "path": FOLDER, "filename": slug + ".json"}

def write(product):
    """Writes a product's file, which is its page."""
    platform.call("manage_resource", dict(address(product["slug"]),
        action = "create",
        if_exists = "replace",
        display_name = product["name"],
        description = "A product page of the store",
        content_type = "application/json",
        index = "none",
        content = json.encode(product),
    ))

def remove(slug):
    """Takes a product's page off the site."""
    platform.call("manage_resource", dict(address(slug), action = "delete", force = True))

def main():
    """Writes the products that changed since the last run and removes the ones that are gone."""
    rows = platform.query(PRODUCTS, connection = CONNECTION)["rows"]
    before = run.state.get("files", {})
    now = {p["slug"]: hash.sha256(json.encode(p)) for p in rows}
    changed = [p for p in rows if before.get(p["slug"]) != now[p["slug"]]]
    gone = [slug for slug in before if slug not in now]
    for product in changed:
        write(product)
    for slug in gone:
        remove(slug)
    platform.save_state({"files": now})
    platform.result({"written": len(changed), "removed": len(gone)})

def test_only_what_changed_is_written():
    """A new product is written, one no longer sold is removed, and one that did not change is left alone."""
    testing.database(CONNECTION, schemas = ["store"])
    platform.execute("DELETE FROM products", connection = CONNECTION)
    platform.execute("INSERT INTO products VALUES ('mug', 'Mug', 12.50, 'mug.png'), ('tee', 'Tee', 20, 'tee.png')", connection = CONNECTION)
    mug = [p for p in platform.query(PRODUCTS, connection = CONNECTION)["rows"] if p["slug"] == "mug"][0]
    testing.answer("manage_resource", {}, {"reference": "mcp:resource:1"}, times = 2)
    testing.set_run(state = {"files": {"mug": hash.sha256(json.encode(mug)), "hat": "old"}})
    main()
    calls = [(c.args["action"], c.args["filename"]) for c in testing.outputs().calls if c.tool == "manage_resource"]
    assert.eq(calls, [("create", "tee.json"), ("delete", "hat.json")])
    assert.eq(testing.outputs().result, {"written": 1, "removed": 1})
    assert.eq(sorted(testing.outputs().state["files"]), ["mug", "tee"])
```

A removed file leaves the site at once and stays in Trash for 30 days, so a
product taken off by mistake can be restored in the portal. Pass
`permanent = True` with the delete when its content must not stay stored.

## The storefront, a site

Create the site (`manage_site create name=store-web`) and have it render the folder:

```
manage_site command=update site=store-web
  media=[{"prefix":"/content/","scope":"global","folder":"sites/store","content":true}]
```

Its `prod` environment is a part of the application (`manage_application add_part
kind=site part_id=store-web/prod release_mode=coupled`), which is what lets its pages
call `/endpoints/store-api/...` on the site's own address. Coupled makes every
release ship it; a part added without `release_mode` is linked and moves only by
`manage_site promote`. Publish these files into `dev`. The layout:

```html _layouts/store.html
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{ item.name | default: page.title }}</title>
<meta property="og:title" content="{{ item.name | default: page.title }}">
<script type="module" src="/app.js"></script>
</head>
<body>
<header><a href="/">Store</a> <a href="/cart">Your cart</a></header>
<main>{{ content }}</main>
</body>
</html>
```

The home page, a page for each product, the cart and the sign-in:

```html index.html
---
layout: store
title: Store
---
<h1>Store</h1>
{% for product in site.data.products %}<p><a href="/products/{{ product.slug }}">{{ product.name }}</a> ${{ product.price }}</p>
{% endfor %}
```

```html product.html
---
layout: store
for_each: products
permalink: /products/{{ item.slug }}.html
---
<h1>{{ item.name }}</h1>
<img src="/images/{{ item.image }}" alt="{{ item.name }}">
<p>${{ item.price }}</p>
<button type="button" data-add="{{ item.slug }}">Add to cart</button>
```

```html cart.html
---
layout: store
title: Your cart
---
<h1>Your cart</h1>
<p id="items"></p>
<form id="checkout"><input name="email" type="email" placeholder="you@example.com" aria-label="Email" required><button>Check out</button></form>
```

```html signin.html
---
layout: store
title: Sign in
---
<p id="signin">Signing you in...</p>
```

`app.js` does what needs the server:

```javascript
// app.js: the cart, the checkout and the sign-in. Every page is complete without it.
const find = (selector) => document.querySelector(selector);

function api(path, body) {
  const init = body === undefined ? {} : {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  };
  return fetch("/endpoints/store-api/" + path, init).then((r) => r.json());
}

const add = find("[data-add]");
if (add) add.onclick = async () => {
  const cart = await api("cart", { slug: add.dataset.add });
  add.textContent = "In your cart: " + cart.items;
};

const items = find("#items");
if (items) items.textContent = (await api("cart")).items + " items";

const checkout = find("#checkout");
if (checkout) checkout.onsubmit = async (event) => {
  event.preventDefault();
  const order = await api("checkout", { email: checkout.email.value });
  items.textContent = order.error || "Order " + order.order + " is placed: $" + order.total;
};

const signIn = find("#signin");
if (signIn) {
  const done = await api("signin/verify", { token: new URLSearchParams(location.search).get("token") });
  signIn.textContent = done.error || "You are signed in as " + done.email + ".";
}
```

`sitemap.xml` is rendered with the products, so it never goes stale:

```xml
---
---
<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>https://www.store.example/</loc></url>
{% for product in site.data.products %}<url><loc>https://www.store.example/products/{{ product.slug }}</loc></url>
{% endfor -%}
</urlset>
```

and `robots.txt` names it:

```text
User-agent: *
Allow: /
Sitemap: https://www.store.example/sitemap.xml
```

`_headers` sets the policy every page is served with. It names the payment
processor's script, its hosted card fields and its API, and nothing else:

```text
/*
  Content-Security-Policy: default-src 'self'; script-src 'self' https://js.stripe.com; frame-src https://js.stripe.com https://*.js.stripe.com; connect-src 'self' https://api.stripe.com; img-src 'self' data:; style-src 'self' 'unsafe-inline'; form-action 'self'; base-uri 'none'
  Permissions-Policy: camera=(), microphone=(), geolocation=()
```

`404.html` is the not-found page:

```html
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Not found</title></head>
<body><h1>We could not find that page.</h1><a href="/">Back to the store</a></body></html>
```

Product images ship with the site's release under `images/`, named with a hash of
their content (`images/tee.3f2a9c1b.png`), or live in a mounted media folder when
staff add them. Either way a name carrying a hash is kept by browsers for good
(`Cache-Control: immutable`) on
a public domain, and a new image is a new name. Make each in several sizes:
mcp:knowledge_page:platform-fast-sites.

Publish the files with `manage_site publish site=store-web files=[...]` into
`dev`, check them at the dev address, and the application's `release` moves
`prod` to what `dev` serves.

## 4. The session: a cart in a cookie

A handler called from the site's address reads the application's cookies as
`req["cookies"]` and sets them by returning `"cookies"`, exactly as on the
application's own page address. The platform writes each under `__Host-app-`
over https (`app-` over plain http), so a handler sees and sets only `cart`,
never a platform cookie, and the browser keeps it to the one hostname. A
request other than GET or HEAD reaches the handler with no cookies unless it
comes from the site's own address, so another site cannot post into a
visitor's cart; the storefront's own `fetch` calls do. A cookie lives at most
400 days, and `max_age: 0` deletes it.

## 5. Checkout with hosted payment fields

The card number never touches the shop: the processor's hosted fields run in a
frame from its own site, which `_headers` allows (`frame-src`), along with its
script (`script-src`) and its API (`connect-src`). The order is written before
the payment, in one transaction with its confirmation mail (`check_out`
above), and the checkout step passes the order id to the processor as the
payment's metadata.

The processor confirms a payment by calling the platform server to server,
signed. An administrator creates a webhook source for it (Admin > Webhooks,
Sender Stripe, which is `auth.preset: "stripe"`, with the endpoint's signing
secret), and the processor is given `https://<platform>/hooks/store-payments`.
The source checks the signature and the timestamp before it stores anything; a
request that fails is refused and never becomes an event. A script with a
webhook handler for the source (`manage_script command=handler_set
kind=webhook event_source=store-payments`) marks the order paid:

```python
MARK_PAID = "UPDATE orders SET paid_at = now() WHERE id = :id AND paid_at IS NULL"

def main():
    """Marks the order a successful payment names as paid; other events change nothing."""
    event = run.event["payload"]
    if event.get("type") != "payment_intent.succeeded":
        platform.result({"paid": None})
        return
    order_id = int(event["data"]["object"]["metadata"]["order_id"])
    platform.execute(MARK_PAID, connection = "orders", params = {"id": order_id})
    platform.result({"paid": order_id})
```

## 6. Sign-in by an emailed link

A returning customer asks for a link and opens it from their mail
(`sign_in` above). The link carries a token from `platform.mint_token`, single
use and good for 15 minutes, signed with a key derived from a stored secret
(Admin > Secrets, `store-sign-in`, with `allow_connections:
["script_token"]`). A token minted in an endpoint request is bound to that
endpoint, so it opens nothing else. The link opens the site's `/signin` page,
whose script posts the token to `signin/verify`.

The second use of a link answers `used` on any replica, because the verify
that accepts a token records it in PostgreSQL. The token is in the mail's row,
in the outbox event and in the audit row of the call that sends it; being
single use and short-lived is what keeps those copies from signing anyone in
later.

## 7. Transactional email from the outbox

A customer's mail goes through the shop's own email service, never through
`notify`, which is for the people who run the shop
(mcp:knowledge_page:platform-application-email). The mail provider is an `api`
connection (an administrator adds it under Admin
> Connections with the provider's base URL, `auth_mode: api_key` and the key as
`{{secret:mail-provider-key}}`). An administrator creates a webhook source with
input `postgres`, mode `outbox` and the schema's `outbox` table, and one script
holds two handlers, a webhook handler for that source and a schedule: an event
sends its mail at once, and the schedule sends whatever is still owed.

```python
CONNECTION = "orders"
PROVIDER = "mail-provider"
SEND_PATH = "/v1/send"

READ_MAIL = "SELECT id, recipient, subject, body FROM mails WHERE id = :id AND sent_at IS NULL"
UNSENT = """
    SELECT id, recipient, subject, body FROM mails
     WHERE sent_at IS NULL AND attempts < 10 AND (attempts > 0 OR created_at < now() - interval '10 minutes')
     ORDER BY created_at LIMIT 50
"""
MARK_SENT = "UPDATE mails SET sent_at = now(), attempts = attempts + 1, last_error = NULL WHERE id = :id"
MARK_FAILED = "UPDATE mails SET attempts = attempts + 1, last_error = :error WHERE id = :id"

def send(mail):
    """Sends one mail through the provider, records what happened, and returns whether it was taken."""
    res = platform.call("api_invoke_endpoint", {
        "connection": PROVIDER,
        "method": "POST",
        "path": SEND_PATH,
        "headers": {"Idempotency-Key": "store-mail-" + str(mail["id"])},
        "body": {"to": mail["recipient"], "subject": mail["subject"], "text": mail["body"]},
        "purpose": "Sends a store mail.",
    }, on_error = "return")
    status = res.get("status", 0)
    if "error" in res or status < 200 or status > 299:
        reason = res["error"]["message"] if "error" in res else "the provider answered " + str(status)
        platform.execute(MARK_FAILED, connection = CONNECTION, params = {"id": mail["id"], "error": reason})
        return False
    platform.execute(MARK_SENT, connection = CONNECTION, params = {"id": mail["id"]})
    return True

def owed(event):
    """The mails a run sends: the one its event names, or on a scheduled run every mail still owed."""
    if event == None:
        return platform.query(UNSENT, connection = CONNECTION)["rows"]
    if event["payload"]["op"] != "INSERT":
        return []
    return platform.query(READ_MAIL, connection = CONNECTION, params = {"id": event["payload"]["row"]["id"]})["rows"]

def main():
    """Sends the mails this run owes and reports how many the provider took."""
    platform.result({"sent": len([m for m in owed(run.event) if send(m)])})

def owed_mail():
    """A database built from the migrations, holding one mail still owed; returns its id."""
    testing.database(CONNECTION, schemas = ["store"])
    added = platform.execute(
        "INSERT INTO mails (recipient, subject, body) VALUES (:to, 'Your order', 'Thank you.') RETURNING id",
        connection = CONNECTION,
        params = {"to": "ann@example.com"},
    )
    return added["rows"][0]["id"]

def state_of(mail_id):
    """Whether a mail was sent, and how many sends were tried."""
    rows = platform.query("SELECT sent_at IS NOT NULL AS sent, attempts FROM mails WHERE id = :id",
                          connection = CONNECTION, params = {"id": mail_id})["rows"]
    return rows[0]

def test_an_event_sends_its_mail_to_its_recipient():
    """The mail an inserted row names goes to the provider once, to its recipient, and is marked sent."""
    mail_id = owed_mail()
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER, "path": SEND_PATH}, {"status": 202, "body": {}})
    sent = [m for m in owed({"payload": {"op": "INSERT", "row": {"id": mail_id}}}) if send(m)]
    assert.eq(len(sent), 1)
    sends = [c for c in testing.outputs().calls if c.tool == "api_invoke_endpoint"]
    assert.eq([c.args["body"]["to"] for c in sends], ["ann@example.com"])
    assert.eq(state_of(mail_id), {"sent": True, "attempts": 1})

def test_a_provider_that_is_down_leaves_the_mail_for_the_schedule():
    """A failed send records the attempt, and the next scheduled run sends the mail."""
    mail_id = owed_mail()
    down = {"category": "upstream_unavailable", "retryable": True, "message": "connection refused"}
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER}, error = down)
    assert.eq([send(m) for m in owed({"payload": {"op": "INSERT", "row": {"id": mail_id}}})], [False])
    assert.eq(state_of(mail_id), {"sent": False, "attempts": 1})
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER}, {"status": 202, "body": {}})
    assert.eq([send(m) for m in owed(None)], [True])
    assert.eq(state_of(mail_id), {"sent": True, "attempts": 2})
```

Add its handlers with `manage_script handler_set`: `kind: "webhook"` with the
source as `event_source`, and `kind: "schedule"` with `cron: "*/10 * * * *"`.
The platform does not run a failed run again on its own, which is why the
failure is recorded in `attempts` and `last_error` and the schedule picks it up:
a provider that is down delays the mail, never the order, which committed
before any mail was tried. The `Idempotency-Key` lets a provider that honors it
drop a second send of one mail.

An audit row holds a call's arguments, so every recipient address and mail body
sent through the provider is kept in the audit log for its retention period
(`audit.retention_days`). Tell your customers, or keep the bodies to what they
must say.

## 8. Abuse limits

`ip_rate_limit` is how many requests one visitor's address may make a minute
on each replica, beside `rate_limit` for the whole endpoint. An IPv6 visitor is
counted by their /64. The handler reads the same address as `req["client_ip"]`.
Behind a load balancer or ingress the platform sees only the proxy unless
`server.trusted_proxies` names it; with no proxy trusted, `handler_set` warns
that every visitor then shares one address and one limit.

Asking for a sign-in link costs the shop a mail, so put it behind a bot check
too: bind the request as its own endpoint, `store-signin`, with `auth_mode:
"bot_check"`, a check named under Admin > Settings > Bot protection, and the
site's address in `allowed_origins`. The page loads the platform's solver from
the platform's host (name it in `_headers` under `script-src` and
`connect-src`), answers with `PlatformBotCheck.answer("store-signin", {base:
"https://<platform>"})` and posts to `/endpoints/store-signin` on its own
address with the answer in the header the solver names.

## 9. The shop's own hostnames

An administrator adds `www.store.example` to the site's `prod` as a public
domain and its primary (`manage_site add_domain hostname=www.store.example
site=store-web environment=prod public=true primary=true`), then the apex
hostname beside it as a redirect (`manage_site add_domain hostname=store.example
site=store-web environment=prod public=true mode=redirect`). The platform's
gateway answers every request to `store.example` with a permanent redirect
(301; 308 for a method other than GET and HEAD) to `www.store.example`, path
and query kept (`store.example/products/tee?ref=ad` arrives at
`www.store.example/products/tee?ref=ad`). Either hostname can be the primary:
`set_domain hostname=store.example primary=true`, then `set_domain
hostname=www.store.example mode=redirect`, turns it around, with no release.
Promote and rollback leave it alone.

An application served by its page endpoints rather than by a site takes a
hostname of its own the same way, `manage_site add_domain
hostname=www.store.example application=store public=true`.

## 10. Pages an endpoint builds

Only a page that differs for each visitor, or must be right to the second, is built
by an endpoint: one bound with `response_mode: "page"` on the application's own
address, whose path ends in a catch-all. Its content policy lists the sites the page
frames, calls and posts to (`page_frame_origins`, `page_connect_origins`,
`page_form_origins`). See mcp:knowledge_page:platform-pages-and-sites. A catalog, a
post or a listing never is: each visit would run a script to make the same page.

Both the JSON API and a rendered page are sent brotli or gzip when the browser
accepts it and the answer is text of 1 KiB or more, with nothing to set. An
answer from a run that called `platform.mint_token` or `platform.decrypt` is sent
as it is, so a secret is never compressed beside text a visitor can choose.

## 11. The same pieces for other sites

- **A marketing site**: a static site, its layout rendered from `_layouts` at
  publish, its news from a content folder, images in a mounted media folder, `_redirects` for old addresses,
  `_headers` for its policy, and a public domain. It needs no application.
- **A company intranet**: a site whose environments stay private. Every
  address asks for the platform's sign-in and opens only to the people and
  personas it is shared with (`manage_site grant`, `level=view`), or to every
  internal person (`internal_view`). Its pages read who signed in from
  `/_viewer`, and as a part of an application its `/endpoints/<name>` run as
  that person, so an authenticated endpoint applies its own rules to them.
- **A partner portal**: a site whose people sign in with the partner's own
  provider (see People your own identity provider signs in above), its
  permissions in the application's own table keyed on `issuer` and `subject`.
- **A single-page application**, for a tool people work in rather than pages they
  read: one shell page, `/* /index.html 200` in `_redirects`, and the API it calls
  on its own address.

## 12. The release

Add the parts (the schema, `store-api`, `store-catalog`, `store-signin`,
`store-mail`, `store-paid`, the two webhook sources, and `store-web/prod` with
`release_mode=coupled`) and `release`, as on
mcp:knowledge_page:platform-applications. The endpoints, events and schedule
then run the pinned versions, the release moves `store-web`'s `prod` to the
release the environment before it serves (its `dev` here), and a change is
tested and released as a whole. Add a `stage` between `dev` and `prod` and a
release ships what was promoted to `stage`, not what is being changed in `dev`.

To test the shop on its own data before visitors see it, give the
application a `dev` environment too (`add_environment environment=dev`):
`store-web/dev` then calls the store's `dev`, which runs in a schema of its
own, so a test order never reaches `prod`'s rows. Set the payment processor's
sandbox and live values as one variable per environment, as
mcp:knowledge_page:platform-application-environments shows.

## 13. Running the shop

- **Maintenance**: `manage_site command=set_environment site=store-web
  environment=prod status=offline message="Back at 2pm while we update prices."
  back_at=2026-11-14T14:00:00Z` answers every address of `prod`, its public
  domains included, with 503 and the platform's offline page showing that
  message as text. The release stays where it is; `status=online` serves it
  again.
- **Sending visitors elsewhere for a while**: `status=redirect
  redirect_to=https://status.store.example keep_path=true` answers every
  address with a 302 to another https site, keeping the path and query.
- **Is it slow?**: `manage_site command=get site=store-web` answers `traffic`,
  the last 24 hours of requests and p50/p95/p99 latency for the site and each
  environment; the portal's Traffic tab charts the same.
- **Who moves `prod`**: a `promote` or `rollback` that an agent asks for on an
  environment people use waits on a person, as on
  mcp:knowledge_page:platform-pages-and-sites, unless an administrator set
  the environment's `who_may_release` to `anyone`. A domain an agent asks to
  make public waits on a person either way.
