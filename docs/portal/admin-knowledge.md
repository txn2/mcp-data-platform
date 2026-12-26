---
description: Reviewing captured insights, with the current state of the tables beside each claim.
---

# Knowledge Review

Insights are reviewed under **Knowledge > Insights** at `/portal/knowledge/insights?of=review`. The review goes by the `apply_knowledge` tool, not by the admin role: whoever holds it sees what everyone found and may decide.

## One after the other

The list shows what waits, the longest waiting first. An insight opens on a page of its own, with who found it, in which session, how sure they were, the tables and pages it is about, and what could be changed with it.

| Key | What it does |
|-----|--------------|
| `A` | approves the insight and opens the next one |
| `D` | asks for a reason and declines |
| `J`, `K` | open the next and the previous one |

Each decision can be undone from the message that confirms it. Several insights can be declined for one reason from the list. An insight whose text was corrected while it was open is not approved until the new text was read.

![Insight review](../images/screenshots/light/admin-knowledge-insight-detail-light.webp#only-light)![Insight review](../images/screenshots/dark/admin-knowledge-insight-detail-dark.webp#only-dark)

Approving changes nothing in the catalog or on a page yet: an assistant writes approved insights with `apply_knowledge`. What it wrote stands under **Knowledge > Changesets**, where it can be undone, and on the insight itself. The list reads `/api/v1/portal/knowledge/changesets` (#2337).

## Observed warehouse state

When a waiting insight names a table that the platform can query, its page shows the table as it is now: its name, its connection and about how many rows it has.

![Insight review with the table as it is now](../images/screenshots/light/admin-knowledge-insight-observed-light.webp#only-light)![Insight review with the table as it is now](../images/screenshots/dark/admin-knowledge-insight-observed-dark.webp#only-dark)

When the insight states a number and the table has a different one, both are named. That is advice: an estimate is an estimate, the number may be about something else, and both decisions stay open.

![Insight review with two different numbers](../images/screenshots/light/admin-knowledge-insight-conflict-light.webp#only-light)![Insight review with two different numbers](../images/screenshots/dark/admin-knowledge-insight-conflict-dark.webp#only-dark)

Row counts are off by default, because `COUNT(*)` can scan a whole table (`enrichment.estimate_row_counts`, see [Configuration](../server/configuration.md)). Without them the page still says that the table is there and can be queried.

![Insight review without a row count](../images/screenshots/light/admin-knowledge-insight-no-estimate-light.webp#only-light)![Insight review without a row count](../images/screenshots/dark/admin-knowledge-insight-no-estimate-dark.webp#only-dark)

Nothing of this is shown for an insight that was decided, for a table that cannot be found or does not answer in time, or without a query engine.

The portal has no list of everyone's memories. An administrator reads them through the [Admin API](../knowledge/admin-api.md).
