# Building an application on the platform

An application is a system built entirely in the platform: its data in an
application database, its API and pages as endpoints and forms, its side
effects as events, its user interface as a site, and its upkeep as
scheduled scripts. `manage_application` names all of it as one record and
releases it as a pinned set. This page builds one end to end, a small shop,
with platform tools alone. Its customers are platform users; a shop for the
public, whose visitors have no account, is
mcp:knowledge_page:platform-public-applications.

Files an application makes belong in Resources (`manage_resource`) and its rows
in its application database or a registered table; `s3_list` and `s3_object`
are for buckets that live outside the platform, such as a partner's delivery
bucket, never a way around a refusal.

```mermaid
flowchart LR
  S["manage_schema<br/>migrations"] --> D[("application database<br/>products, inventory,<br/>orders, order_lines")]
  F["checkout form<br/>form_submit"] -- "one transaction" --> D
  A["shop-api endpoint<br/>handle(req)"] --> D
  D -- "outbox trigger" --> W["webhook source<br/>postgres outbox"]
  W --> C["confirmation script<br/>per event"]
  M["maintenance script<br/>scheduled"] --> D
  U["storefront site"] --> A
  R["manage_application<br/>release"] -. "pins" .-> F & A & C & M & U & S
```

## The order of work

1. The application, then its schema as a part: `manage_application` `create`,
   and `add_part` with `kind: "schema"`. A schema exists only inside the
   application holding it, so this comes before its first migration.
   Every table, constraint and policy is then a migration added with
   `manage_schema` `add`, planned and applied. The schema is the contract the
   scripts are written against; `manage_schema describe` reads it back.
2. Scripts against the schema, each with tests that run on a throwaway copy
   of the database (`testing.database`).
3. The front: an endpoint for the JSON API, a form for anything a person
   submits, a site for the pages.
4. Side effects as events: a row the application writes becomes an event a
   script handles, never a call made inside the transaction.
5. Upkeep as a schedule: maintenance and reports run on a timer.
6. A release, which pins all of it.

A system usually grows into this order rather than starting from it: an
application that began on scratch tables or files, with a few scripts and a
site, gains a database when it needs one. It takes the schema on the same
way, `add_part` with `kind: "schema"`, at any time; nothing is deleted or
created again, and its releases keep their history. A schema whose migrations
were applied before it was added is adopted: the next release applies nothing
already applied and records the schema's migration version, and a rollback
never reverts a migration no release applied. Move the scripts to the schema,
then release.

The design pages for the database are
mcp:knowledge_page:platform-application-databases and
mcp:knowledge_page:platform-postgres-write-patterns onward; this page is how
the parts fit.

## 1. The schema

First the application and its schema:

1. `manage_application` `create` with `name: "shop"`. A site and an application
   cannot share a name, because both answer under the pages domain, and an
   application's name cannot hold `--`, which is kept for a site environment's
   address, `<site>--<env>`.
2. `add_part` with `application: "shop"`, `kind: "schema"` and `part_id:
   "orders/shop"`: the schema `shop` on the application database connection
   `orders`. The connection must be an existing application database
   connection (kind `appdb`) your persona reaches; with only one, the schema
   alone (`part_id: "shop"`) names it, and with several the refusal lists them.
   No application command creates or changes a connection; an administrator
   configures it. An application holds one schema, and a schema belongs to one
   application: a schema another application holds is refused naming it.

Adding the schema creates the application's run role, `shop_run_` followed by
eight characters derived from the database's name, which every
statement of the application's scripts logs in as (below). Each environment
added later runs in a schema of its own with a run role of its own
(mcp:knowledge_page:platform-application-environments). `manage_schema`
refuses to add, plan or apply a migration on a schema no application holds,
naming this call.

Each block below is one migration. Add each with `manage_schema` `add`
(`connection: "orders"`, `schema: "shop"`, `version`, `name`, `up`, and a
`down` that undoes it), read `plan`, then `apply`. A migration runs with its
environment's schema as its search path, and so does every statement of the
application's scripts, so both name tables bare: `orders`, never
`shop.orders`. A name written with the schema would reach that schema from
every environment, so a migration naming one is refused when it is added, and
a script save that adds one is refused naming the line. The checks below are
the database's, so every write path is held to them, the checkout included.

```sql
CREATE TABLE products (
    sku         text PRIMARY KEY,
    name        text NOT NULL,
    price       numeric(10,2) NOT NULL CHECK (price >= 0),
    active      boolean NOT NULL DEFAULT true
);

CREATE TABLE inventory (
    sku         text PRIMARY KEY REFERENCES products (sku),
    on_hand     integer NOT NULL CHECK (on_hand >= 0)
);
```

`on_hand >= 0` is what keeps a checkout from overselling: the decrement that
would take stock below zero fails, and the transaction it is in rolls back.

```sql
CREATE TABLE orders (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_email  text NOT NULL,
    total           numeric(10,2) NOT NULL DEFAULT 0,
    placed_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE order_lines (
    order_id    bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    sku         text NOT NULL REFERENCES products (sku),
    qty         integer NOT NULL CHECK (qty > 0),
    price       numeric(10,2) NOT NULL,
    PRIMARY KEY (order_id, sku)
);

CREATE INDEX order_lines_sku ON order_lines (sku);
CREATE INDEX orders_customer ON orders (customer_email, placed_at DESC);
```

A customer sees only their own orders. The policy reads `mcp.email`, which
the platform sets in every transaction: an authenticated endpoint's caller,
empty on a public one, so an empty setting matches no row. `FORCE` holds the
table's owner to the policy too; a superuser or a role with `BYPASSRLS`
passes every policy, so the scripts' statements log in as an ordinary role
(below).

```sql
ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
ALTER TABLE orders FORCE ROW LEVEL SECURITY;
CREATE POLICY own_orders ON orders
    USING (customer_email = nullif(current_setting('mcp.email', true), ''))
    WITH CHECK (customer_email = nullif(current_setting('mcp.email', true), ''));

ALTER TABLE order_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY own_lines ON order_lines
    USING (EXISTS (SELECT 1 FROM orders o WHERE o.id = order_id));
```

A line is visible when its order is, because the subquery is itself held to
the orders policy.

The order confirmation is an event, so the schema writes one for each new
order. `manage_schema` `add` with `template="outbox"` and `capture=["orders"]`
writes that migration: an outbox table, a trigger that copies each inserted,
updated or deleted order into it, and a notification on its channel. Add and
apply it like the others.

The schema is owned by the connection's user, which runs its migrations; the
application's statements never run as the owner. They log in as the run role
of their environment's schema, the role the platform created when the schema
was added (or the environment, for one added later), with no `SUPERUSER` and
no `BYPASSRLS`, so the policies above hold it. Its grants come from the
platform: after each release and promote applies migrations, the run role of
that environment's schema is granted `USAGE` on the schema and `SELECT`,
`INSERT`, `UPDATE` and `DELETE` on every table, sequence and routine in it,
and nothing on any other schema. A migration names no role: one that creates,
alters, drops or grants to a role, `PUBLIC` included, is refused when it is
added, since the same migration applies to every environment's schema and a
role belongs to the whole server. A shop built before environments, whose
migrations defined `shop_write`, keeps its run role a member of it as well. A
migration never gives a role a password; one that does is refused.

Its scripts' statements cannot change a table (`DROP TABLE`, `ALTER TABLE`,
`CREATE TABLE` are refused by the database); every change to the schema is a
migration a release applies. Only the shop's own scripts reach `shop`:
another application's script is refused by the database, with an error
naming the shop and saying to use its endpoints and exports, and adding a
script that uses `shop` to another application is refused. A run in one
environment reaches only that environment's schema: a statement naming
another's is refused by the database (`permission denied for schema shop`).
More on the roles is on mcp:knowledge_page:platform-application-databases.

## 2. The checkout, in one transaction

The checkout is a form: `form_spec` returns the fields, `form_submit` places
the order. Everything it writes is one `platform.transaction`, so either the
order, its lines and the stock decrements all commit, or none do. The order's
`customer_email` is written from `mcp.email` in SQL, never from a submitted
field, so a submission cannot claim another customer. Preview the form with
`manage_script command=form_preview` before binding it; the checkout is
served to people who are not signed in only at a version an administrator
approved (`manage_approval`), so request that approval early.

```python
CONNECTION = "orders"

PLACE_ORDER = """
    INSERT INTO orders (customer_email)
    VALUES (nullif(current_setting('mcp.email', true), ''))
    RETURNING id
"""

ADD_LINE = """
    INSERT INTO order_lines (order_id, sku, qty, price)
    SELECT :order_id, sku, :qty, price FROM products WHERE sku = :sku AND active
"""

TAKE_STOCK = "UPDATE inventory SET on_hand = on_hand - :qty WHERE sku = :sku"

SET_TOTAL = """
    UPDATE orders SET total = (SELECT sum(qty * price) FROM order_lines WHERE order_id = :id)
     WHERE id = :id
"""

def lines_of(values):
    """Returns the submitted lines that name a product and a quantity."""
    out = []
    for n in ["1", "2"]:
        sku, qty = values.get("sku_" + n, ""), values.get("qty_" + n, "")
        if sku and qty:
            out.append({"sku": sku, "qty": int(qty)})
    return out

def place(lines):
    """Places one order and its lines and takes their stock, in one transaction."""

    def work(tx):
        """Writes the order, its lines and the stock, and returns the order id."""
        order_id = tx.query(PLACE_ORDER)["rows"][0]["id"]
        for line in lines:
            tx.execute(ADD_LINE, params = {"order_id": order_id, "sku": line["sku"], "qty": line["qty"]})
            tx.execute(TAKE_STOCK, params = line)
        tx.execute(SET_TOTAL, params = {"id": order_id})
        return order_id

    return platform.transaction(CONNECTION, work, on_error = "return")

def form_spec(req):
    """The checkout form: up to two products and their quantities."""
    products = platform.query("SELECT sku, name FROM products WHERE active ORDER BY name", connection = CONNECTION)
    choices = [{"value": p["sku"], "label": p["name"]} for p in products["rows"]]
    return {
        "fields": [
            {"name": "sku_1", "type": "single_choice", "required": True, "label": "Product", "choices": choices},
            {"name": "qty_1", "type": "number", "required": True, "label": "Quantity", "min": 1, "max": 100},
            {"name": "sku_2", "type": "single_choice", "label": "Second product", "choices": choices},
            {"name": "qty_2", "type": "number", "label": "Second quantity", "min": 1, "max": 100},
        ],
        "confirmation": "Thank you. Your order is placed.",
    }

def form_submit(req, values):
    """Places the order; refuses the form when the stock is short."""
    got = place(lines_of(values))
    if type(got) == "dict" and got.get("error"):
        if "check_violation" in str(got["error"]):
            return {"errors": {"qty_1": "There is not enough stock for this order."}}
        fail("the order was not placed: " + str(got["error"]))
    return {"confirmation": "Thank you. Order " + str(got) + " is placed."}
```

What the user sees is the form; what the database sees is one transaction
whose last decrement either fits or rolls the whole order back. The
`order_lines` insert reads the price from `products`, so the price is the
shop's, not the submission's.

The built-in example `example-shop-checkout` (`manage_script` `get`) is this
script with its tests: each runs on a copy of the database built from the
migrations, with fixtures written by the test.

Bind it as a form on an authenticated endpoint, so `mcp.email` is the
signed-in customer: `manage_script` `handler_set` with `kind: "endpoint"`,
`endpoint: "checkout"`, `methods: ["GET", "POST"]`, `auth_mode: "authenticated"` and the
personas that may order as `callers`.

## 3. The JSON API

One script answers the API: products for anyone, orders for the caller.

```python
CONNECTION = "orders"

def products():
    """The active products with their stock."""
    rows = platform.query("""
        SELECT p.sku, p.name, p.price, i.on_hand
          FROM products p JOIN inventory i USING (sku)
         WHERE p.active ORDER BY p.name
    """, connection = CONNECTION)
    return {"json": {"products": rows["rows"]}}

def my_orders():
    """The caller's orders, newest first: the policy hides everyone else's."""
    rows = platform.query("""
        SELECT o.id, o.total, o.placed_at,
               json_agg(json_build_object('sku', l.sku, 'qty', l.qty) ORDER BY l.sku) AS lines
          FROM orders o JOIN order_lines l ON l.order_id = o.id
         GROUP BY o.id ORDER BY o.placed_at DESC
    """, connection = CONNECTION)
    return {"json": {"orders": rows["rows"]}}

def handle(req):
    """Routes /products and /orders."""
    if req["params"]["resource"] == "products":
        return products()
    if req["params"]["resource"] == "orders":
        return my_orders()
    return {"status": 404, "json": {"error": "no such resource"}}

def main():
    """Drafts one request for the products."""
    platform.result(handle({"method": "GET", "path": "/endpoints/shop/products", "params": {"resource": "products"}, "caller": None}))

def test_the_products_and_an_unknown_resource():
    """Lists the products with their stock, and answers 404 for anything else."""
    testing.database(CONNECTION, schemas = ["shop"])
    platform.execute("DELETE FROM inventory", connection = CONNECTION)
    platform.execute("DELETE FROM products", connection = CONNECTION)
    platform.execute("INSERT INTO products (sku, name, price) VALUES ('mug', 'Mug', 12.50)", connection = CONNECTION)
    platform.execute("INSERT INTO inventory (sku, on_hand) VALUES ('mug', 5)", connection = CONNECTION)
    main()
    listed = testing.outputs().result["json"]["products"]
    assert.eq([(p["sku"], p["on_hand"]) for p in listed], [("mug", 5)])
    assert.eq(handle({"params": {"resource": "orders"}})["json"]["orders"], [])
    assert.eq(handle({"params": {"resource": "carts"}})["status"], 404)
```

Bind it with `path: "/{resource}"` and `auth_mode: "authenticated"`; the
orders query needs no `WHERE` for the caller, because the database adds it.

## 4. The confirmation, as an event

An administrator creates a webhook source with input `postgres`, mode
`outbox`, the connection and the outbox table the template made (Admin >
Webhooks, or `POST /api/v1/admin/webhooks/sources` through the platform-admin
connection). Each order the trigger copies becomes one event, and the
confirmation script runs for the source through a webhook handler
(`manage_script` `handler_set` with `kind: "webhook"` and `event_source`), so
it runs once per order:

```python
PROVIDER = "mail-provider"
SEND_PATH = "/v1/send"

def confirm(event):
    """Mails the buyer the confirmation of the order an event carries; other changes send nothing."""
    if event["payload"]["op"] != "INSERT":
        return False
    row = event["payload"]["row"]
    res = platform.call("api_invoke_endpoint", {
        "connection": PROVIDER,
        "method": "POST",
        "path": SEND_PATH,
        "headers": {"Idempotency-Key": event["id"]},
        "body": {
            "to": row["customer_email"],
            "subject": "Order " + str(row["id"]) + " is placed",
            "text": "Thank you for your order. We write again when it ships.",
        },
        "purpose": "Mails an order's confirmation to its buyer.",
    })
    if res["status"] < 200 or res["status"] > 299:
        fail("the email service answered " + str(res["status"]))
    return True

def main():
    """Confirms the order this run's event carries."""
    platform.result({"sent": confirm(run.event)})

def test_a_new_order_is_confirmed_to_its_buyer_and_an_update_is_not():
    """An inserted order sends its buyer one mail under the event's id; an update sends none."""
    order = {"id": 7, "customer_email": "ann@example.com"}
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER, "path": SEND_PATH}, {"status": 202, "body": {}})
    assert.true(confirm({"id": "evt-7", "payload": {"op": "INSERT", "row": order}}))
    assert.true(not confirm({"id": "evt-8", "payload": {"op": "UPDATE", "row": order}}))
    sends = [c for c in testing.outputs().calls if c.tool == "api_invoke_endpoint"]
    assert.eq(len(sends), 1)
    assert.eq(sends[0].args["body"]["to"], "ann@example.com")
    assert.eq(sends[0].args["body"]["subject"], "Order 7 is placed")
    assert.eq(sends[0].args["headers"], {"Idempotency-Key": "evt-7"})

def test_a_refused_mail_fails_the_run():
    """An email service that refuses the mail fails the run, which tells the script's owner."""
    testing.answer("api_invoke_endpoint", {"connection": PROVIDER}, {"status": 422, "body": {}})
    event = {"id": "evt-9", "payload": {"op": "INSERT", "row": {"id": 9, "customer_email": "ann@example.com"}}}
    assert.contains(assert.fails(lambda: confirm(event)), "422")
```

`mail-provider` is an `api` connection to the shop's own email service, which an
administrator adds once
(mcp:knowledge_page:platform-adding-a-connection#an-email-service-for-an-application).
A buyer is a customer of the shop, so the mail goes out under the shop's name
and domain. `platform.notify` is for the people who run the shop, such as a
message to the packing team; which one sends what is on
mcp:knowledge_page:platform-application-email. The event's id is the
`Idempotency-Key`, so a provider that honors it drops a second send of one
confirmation. The mail is sent after the order commits, by a run of its own: an
email service that is down fails that run and never the checkout, and an order
cannot be confirmed without existing. The mail gives no total: the event holds
the order as it was inserted, before its lines were priced.

## 5. Upkeep

A scheduled script keeps the database healthy: the built-in example
`example-nightly-maintenance` analyzes it and vacuums the tables that churn,
outside any transaction. Give it a schedule with `manage_script`
`handler_set` and `kind: "schedule"`. Its author's persona must be the administrator or one the
connection's `schema_apply_personas` names. The connection page's Health tab
shows what needs attention, what is worth a look and what was checked and is
fine, judged by the same thresholds the database alerts are posted by,
each finding with its threshold, and the application's slowest statements
when the database installs `pg_stat_statements` (the platform's own
statements are left out, and those of other roles the connection's login
cannot read are counted rather than listed).

## 6. The storefront

The pages are files of a site, `shop-web`, made with `manage_site`
(mcp:knowledge_page:platform-building-a-website): a page that presents the shop
and links to the checkout form, which the platform renders at
`/forms/checkout`. The site's environment becomes a part of the application
(section 7), so the page's script reads the product list from
`/endpoints/shop/products` on the site's own address, as the person signed in
there.

## 7. The release

`manage_application` names the parts and releases them:

1. The application exists with its schema as a part (section 1). `create`
   also takes `connection` and `schema` and adds the schema as `add_part`
   does; an application with no database names neither, and adds a schema
   later when it needs one. Removing the schema (`remove_part`, `kind:
   "schema"`) drops the run role and leaves the schema and its data; on a
   released application it is an administrator's.
2. Each script is drafted, before its first save, with `manage_script
   command=run_draft application=shop`: a script that is not a part yet
   belongs to no application, and its unqualified SQL finds no table.
   `add_part` for each script (`kind: "script"`, its id: checkout, API,
   confirmation, maintenance), the storefront's environment (`kind: "site"`,
   `shop-web/prod`), and the outbox webhook source (`kind: "source"`, its
   name). An asset can no longer be added; one that is a part already stays
   one, and is released with the rest. A part belongs to one
   application; adding one held by another is refused naming it. The owner
   adds the parts they own; an administrator adds a webhook source. On the
   application's portal page the parts are listed by name, and Add parts
   searches the owner's scripts and site environments
   (`<site>/<environment>`, for the sites they own) and, for an
   administrator, webhook sources and every site, by name, and adds several
   at once.
3. `get` shows what a release would change (`pending`), the schema part
   (`schema`: its migration version, the one the current release recorded,
   the pending migrations and the role its scripts log in as), and anything
   a release would refuse (`problems`). `script_parts` describes each script
   part: its name, newest saved version, the version each environment's
   release pins, and its schedules (cron and environment), endpoints and
   webhook sources; a script part that cannot be read is listed with its id
   and the reason. The diagram behind `problems` reads
   which tables each script writes from its source: keep statements as module
   constants or constants of a library the script loads, and pass them as
   lists, through helpers, loops and `+` as you like. A statement built from
   values the script only has when it runs (a table name from a parameter)
   reads as a write to a table chosen when it runs, and a table no part is
   known to write is then reported with the scripts that may write it.
   Each of `findings` holds the parts its sentence names in `parts`.
4. `release` applies the pending migrations to the first
   environment's schema and pins each script's newest version,
   and moves each coupled site environment calling the first environment,
   and each linked one `move_sites` names, to the release the environment
   before it serves (dev at the site's newest), as promoting it would. A
   migration that fails refuses the release and changes nothing.

**Who does it.** Administrators release, promote and roll back everywhere. The
application's owner, who is not one, has the first environment of two or more:

- With one environment, the owner adds one before it (`add_environment
  environment=dev`, no `after`, no rules) and then releases into dev.
- `release` and `rollback environment=dev` are the owner's, and so is an endpoint
  for signed-in people (`handler_set` with `auth_mode: authenticated`) while no
  later environment's release holds the script.
- `promote environment=dev release=<n>` files a request in Approvals and answers
  `APPROVAL_REQUIRED`. An administrator decides it. Then send the same call again:
  one approval promotes that one release once. A newer release in dev needs a
  request of its own, and the approved one can still be promoted by its number.
- The owner's migrations change and read nothing outside dev's schema: no table
  or function of another schema, no `EXECUTE` in a function or a `DO` block, no
  `SECURITY DEFINER`, no operator or cast, no new extension. A function's body is
  written between `$$` and `$$`. The refusal names the
  migration and what it reached; rewrite it, or ask an administrator to release.

From then on the endpoints, the forms, the schedules, the events and
`run_script` run the pinned script versions, and an asset that is a part is
served at its pinned version. Saving a script changes nothing live
until the next release, so an application is edited and tested, then released
as a whole. `rollback` restores the previous release's pins, and reverts the
migrations applied since when each has a down migration; when one has none it
reverts none and says which. `releases` lists every release and what each
changed.

`export` writes a release as a bundle (a managed resource) carrying the
migrations, script versions with every handler each holds (its endpoints,
schedules and webhook sources, each schedule with its environment) and the
recorded runs their tests replay, and naming the connections, secrets, webhook
sources and bot checks they use, and its sites, whose files `manage_site`
exports on their own; it carries no secret value, credential, script state or
run history. A recording holds the answers its run's calls were given, which can
include rows. On another deployment `import` reads the bundle with `map` naming
the local connection, secret, source and bot check for each name, is refused
until every name is mapped, puts every script through this deployment's save
gate (format, lint, its tests against the carried recordings, coverage) and
refuses the import naming any script the gate refuses, all before anything is
written, then creates or releases the application there. The answer counts the
schedules it added in `schedules_off`, each turned off until someone turns it
on, and names in `left_out` the sites and assets the application there does not
have. A migration that writes a credential (`PASSWORD '...'`) is refused when it
is added, so no bundle ever carries one.

**Environments (#2696, #2709).** An application starts with one environment,
prod. `add_environment` with `environment: "dev"` and no `after` puts dev
first, so releases land there: `release` lands in the first environment,
`promote` with `environment: "dev"` copies dev's release to prod, applying the
migrations it recorded to prod's schema first, and `rollback` with
`environment` moves one back. Each environment runs in a schema of its own
(`shop_dev` for dev unless `schema` names another), built from the last
environment's structure with no rows, and its runs reach no other: dev's runs
read and write dev's rows only. `/endpoints/<name>` serves the last
environment; another answers at `/environments/<env>/endpoints/<name>`. The
application's page lists, on each environment's card, every URL each endpoint
answers at there (the platform's host, the application's own address for the
last environment, each site environment of the environment's name), and
`GET /api/v1/portal/applications/<name>` carries them as `endpoints`. Keep
what differs between environments in variables, not in code: `set_variable`
with `variable`, `value` and `environment` (none sets the default), read in a
script with `platform.env("PAYMENTS_CONNECTION")`. A secret is never a
variable's value: write `{{secret:<name>}}` and the gateway fills it when the
request is sent. In an environment whose `who_may_release` is `people`, your release,
promote or rollback waits on a person: your client asks them, or the call
answers `APPROVAL_REQUIRED` with the address of a request filed in Approvals,
which you give the person, and you call
again with the same arguments once it is approved. The approval covers that one
move of that one release. One with
`released_only` runs only the versions its release holds, so a save reaches it
only once it is promoted there. **An automation never releases**: a script on a
schedule or an event writes rows or replaces a file, and a release is somebody's
decision. An application built before environments names its schema in its SQL: run
`prepare` and save its change before `add_environment`. The whole job, with a
worked example, is mcp:knowledge_page:platform-application-environments.

## Giving it a front

Pages that are the same for everyone are files of a site, and its script calls the
application's endpoints: start at mcp:knowledge_page:platform-building-a-website. A
site's environment can be a part of the application. An endpoint with
`response_mode: "page"` is, for a page that differs for each visitor, a working browser page on the
application's own origin:
mcp:knowledge_page:platform-pages-and-sites.

A site part is **linked** (the default) or **coupled** (`release_mode` on
`add_part`, changed with `set_part`). Both call the application's
`/endpoints/<name>` on the site's own address with its cookies and viewer, in
the application environment of the site environment's name: `shop-web/dev`
calls dev, `shop-web/prod` calls prod, and a site environment whose name the
application has no environment of is refused as a part. A linked part moves
only by `manage_site promote` and `rollback`, unless a release names it in
`move_sites`, and a rollback returns it only when the rolled-back release
moved it; a coupled part moves one step when a release reaches the
environment it calls (a release into dev moves `shop-web/dev`, a promote into
prod moves `shop-web/prod`) and returns with that environment's rollback. Make a front end coupled when it must ship
with every backend change; leave it linked when it has its own cadence, as one
of several storefronts would.

When a release breaks what front ends call, raise the application's contract
(`update contract_version=<n>`, or `contract` on `release`). A site release
declares the range it works with in an `_application` file at its root,
`{"application": "shop", "contract": ">=2 <4"}`. A release whose contract a site
part's release excludes is refused naming it (`force`, an administrator's, is
recorded), and `manage_site promote` refuses a release that excludes the
contract. Ship a breaking change in order: front ends that accept both
contracts, then the backend with the new one.

## Renaming it

`manage_application update rename_to=<name>` renames an application (its owner
and administrators; Rename on its page in the portal). It keeps its id, parts,
releases, environments, variables, schema and data, and makes and promotes no
release. A name another application or a site holds is refused, as is one
holding `--`.

What moves with the name, which the result's `changes` lists:

- Its own address, `https://<application>.<pages_domain>`. The old address
  stops working at once, and anyone can then take it by creating an
  application or site with that name.
- Its front page, which serves the endpoint named for the application: after
  the rename, the endpoint with the new name. Endpoint names do not change;
  `/endpoints/<old>/` keeps answering.
- Site releases whose `_application` file names the old name drop out of the
  contract check until a release names the new one.
- An environment that signs people in through its own provider needs the new
  `/_auth/app/callback` address added to the provider.

A bundle exported before the rename imports as a new application with the old
name, and text that mentions the old name is not changed. An agent's rename of
an application with an environment only people release into waits on a person:
the client asks them, or a request is filed in Approvals and the call is made
again once it is approved.
