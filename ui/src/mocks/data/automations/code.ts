import { asksOf } from "./asks";
import type { MockAutomation } from "./store";

// The code of the mock automations: enough lines to number, with a test and a
// library, and steps that the flow can show.

const REPORT = `"""Adds up the sales of a week for each store."""
load("lib:date-windows@2", "week_of", "is_holiday")

SALES = "SELECT store, region, sales, returns FROM weekly_store_sales WHERE week = :week"


def net(sales, returns):
    """The sales of a store, without what came back."""
    if returns:
        return sales - returns
    return sales


def pick(rows, region):
    """Only the stores of one region."""
    if region == "All regions":
        return rows
    return [r for r in rows if r["region"] == region]


def main():
    """Reads the sales of a week, takes off the returns and writes a file."""
    week = week_of(run.params["week"])
    # The sales of every store, with what came back.
    rows = platform.query(SALES, connection="warehouse", params={"week": week["first"]})["rows"]
    if not rows:
        fail("there are no sales for this week yet")

    out = []
    for r in pick(rows, run.params["region"]):
        out.append({"store": r["store"], "sales": net(r["sales"], r["returns"])})

    platform.progress(len(out), len(rows), "Stores")
    # One row for each store, for the meeting on Monday.
    platform.export(name="weekly-sales", rows=out, format="csv")
    platform.notify(channel="store-support", title="Weekly sales are ready")
    platform.result({"stores": len(out), "week": week["first"]})


def test_net():
    """Returns are taken off the sales."""
    assert.eq(net(100, 20), 80)


def test_pick():
    """One region leaves the others out."""
    rows = [{"region": "North"}, {"region": "South"}]
    assert.eq(len(pick(rows, "North")), 1)
`;

/** Reads page after page and saves order by order: a run of many calls. */
const ORDERS = `"""Copies the orders of the web shop and adds up the sales of each region."""
load("lib:date-windows@2", "week_of")

TOTALS = "SELECT region, sum(total) AS sales FROM orders WHERE day >= :since GROUP BY region"


def save(order):
    """Saves one order and what was ordered."""
    platform.execute("INSERT INTO orders (number, region, total) VALUES (:number, :region, :total)", connection="store-database", params=order)
    # Each article is a row of its own.
    platform.execute("INSERT INTO order_lines (number, article, amount) SELECT number, article, amount FROM incoming", connection="store-database")


def main():
    """Copies the new orders, then writes the sales of each region."""
    since = run.state.get("since", "2026-01-01")
    for page in range(200):
        # The shop gives 100 orders at a time.
        got = platform.call("api_invoke_endpoint", {"connection": "web-shop", "method": "GET", "path": "/orders", "query": {"page": page, "since": since}})
        if not got["items"]:
            break
        if page == 199:
            fail("There are more than 200 pages. Choose a shorter time.")
        for order in got["items"]:
            save(order)

    totals = platform.query(TOTALS, connection="store-database", params={"since": since})["rows"]
    if run.params.get("region", ""):
        totals = [r for r in totals if r["region"] == run.params["region"]]
    platform.export(name="sales-by-region", rows=totals, format="csv")
    platform.save_state({"since": run.fire_time})


def test_main():
    """The file has a row for each region."""
    testing.replay("au-region-ok")
    main()
    assert.eq(len(testing.outputs().exports[0].rows), 4)
`;

/** Enough steps to be shown in stages. */
const STOCK = `"""Copies the stock of each store to the database that the tills read."""

LEVELS = "SELECT article, store, amount FROM stock_levels WHERE day = :day"
PRICES = "SELECT article, price FROM supplier_prices WHERE day = :day"
COUNTED = "SELECT article, amount FROM till_stock WHERE day = :day"


def check(day):
    """Checks that the files of the day are complete."""
    found = platform.query("SELECT kind FROM file_arrivals WHERE day = :day", connection="warehouse", params={"day": day})["rows"]
    # A file is missing
    if len(found) < 3:
        platform.notify(channel="store-support", title="A stock file is missing")
        fail("The files of the day are not complete")


def copy(day):
    """Copies stock levels and prices to the tills."""
    levels = platform.query(LEVELS, connection="warehouse", params={"day": day})["rows"]
    prices = platform.query(PRICES, connection="warehouse", params={"day": day})["rows"]
    for level in levels:
        platform.execute("INSERT INTO till_stock (article, store, amount) VALUES (:article, :store, :amount)", connection="store-database", params=level)
    for price in prices:
        platform.execute("INSERT INTO till_prices (article, price) VALUES (:article, :price)", connection="store-database", params=price)


def compare(day):
    """Compares the tills with the warehouse."""
    counted = platform.query(COUNTED, connection="store-database", params={"day": day})["rows"]
    # Lists the articles whose amounts are different.
    platform.export(name="stock-differences", rows=counted, format="csv")


def main():
    """Copies the stock of each store to the database that the tills read."""
    day = run.state.get("day", "2026-01-01")
    check(day)
    copy(day)
    compare(day)
    # Only when amounts are different
    if run.params.get("tell", True):
        platform.notify(channel="store-support", title="Stock differences")
    platform.save_state({"day": run.fire_time})
`;

const LIBRARY = `"""The first and last day of a week, a month and a quarter."""

HOLIDAYS = ["12-25", "01-01"]


def week_of(day):
    """The first and the last day of the week that a day is in."""
    first = day.monday()
    return {"first": first, "last": first.add(6)}


def month_of(day):
    """The first and the last day of a month."""
    return {"first": day.replace(day=1), "last": day.month_end()}


def is_holiday(day):
    """Whether the shops are closed on this day."""
    return day.format("01-02") in HOLIDAYS


def test_is_holiday():
    """Christmas is a holiday."""
    assert.eq(is_holiday(date("2026-12-25")), True)
`;

/** What a store fills in before a holiday. Its answers go to a table. */
const FORM = `"""Stores say here when they close on a holiday."""

STORES = ["North", "South", "Harbor", "Airport", "Old Town"]


def early(values):
    """Whether the store closes before five."""
    return values.get("closes_at", "") < "17:00"


def form_spec(req):
    """The questions of the form."""
    return {
        "title": "Hours on a holiday",
        "fields": [
            {"name": "store", "label": "Store", "type": "single_choice", "choices": STORES, "required": True},
            {"name": "day", "label": "Day", "type": "date", "required": True},
            {"name": "closes_at", "label": "Closes at", "type": "text"},
            {"name": "reason", "label": "Why does the store close early?", "type": "long_text"},
        ],
    }


def form_submit(req, values):
    """Saves the hours and thanks the person."""
    if early(values) and not values.get("reason"):
        return {"errors": {"reason": "Say why the store closes early."}}
    platform.execute("INSERT INTO holiday_hours (store, day, closes_at) VALUES (:store, :day, :closes_at)", connection="store-database", params=values)
    return {"confirmation": "Thank you. The hours are saved."}


def test_early():
    """An early closing time is seen."""
    assert.eq(early({"closes_at": "14:00"}), True)


def test_submit():
    """The person is thanked."""
    testing.answer("trino_execute", {}, {"rows": 1})
    answer = form_submit({}, {"store": "North", "day": "2026-12-24", "closes_at": "18:00"})
    assert.eq(answer["confirmation"], "Thank you. The hours are saved.")
`;

const small = (a: MockAutomation) => `"""${a.description || a.name}"""


def main():
    """${a.description || a.name}"""
    rows = platform.query("SELECT * FROM ${a.code.replace(/-/g, "_")}", connection="warehouse")["rows"]
${asksOf(a.id).slice(0, 2).map((p) => `    ${p.name} = run.params["${p.name}"]\n`).join("")}    platform.export(name="${a.code}", rows=rows, format="csv")
    platform.result({"rows": len(rows)})


def test_main():
    """It gives back how many rows there were."""
    testing.replay("run-1")
    main()
    assert.eq(testing.outputs().result["rows"], 0)
`;

const OWN: Record<string, string> = { "script-001": REPORT, "au-region": ORDERS, "au-stock": STOCK };

/** The code as it runs now. A save replaces it. */
const sources = new Map<string, string>();
export const sourceOf = (a: MockAutomation): string => sources.get(a.id) ?? (a.library ? LIBRARY : OWN[a.id] ?? (a.handlers.some((h) => h.type === "form") ? FORM : small(a)));
export const forgetSources = () => sources.clear();
export const saveSource = (a: MockAutomation, source: string) => sources.set(a.id, source);
