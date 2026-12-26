---
description: "The admin Dashboard: what needs attention, and the MCP, API Gateway, Health, Indexing, Events and Delivery history tabs."
---

# Dashboard

The Dashboard is the first page of the administration. It says whether something is wrong, since when, and where to repair it. Below that, six tabs have the numbers: **MCP**, **API Gateway**, **Health**, **Indexing**, **Events** and **Delivery history**.

![Dashboard](../images/screenshots/light/admin-admin-dashboard-light.webp#only-light)![Dashboard](../images/screenshots/dark/admin-admin-dashboard-dark.webp#only-dark)

## What needs attention

The top of every tab lists what is wrong now, such as a system that does not answer, a tool or a connection that fails, a copy of the platform that is almost out of memory, emails that cannot be sent, or items that could not be indexed. Each entry says since when and what it means for people, and has a link to the place that explains it. The tab it belongs to is marked too. When nothing is wrong, one line says so. **Check again** reads everything now, and the line beside it says when it was last checked.

## The time

**1 hour**, **6 hours**, **24 hours**, **7 days** and **Own dates** choose the time that the numbers of a tab are of. The choice is part of the address, so a link opens the same numbers. A figure says how it compares with the same length of time before, and a chart says when its last day or hour is not over yet. **Table** shows the numbers of a chart as a table.

## MCP

What people and assistants asked the platform for, and what failed.

![MCP](../images/screenshots/light/admin-admin-audit-mcp-light.webp#only-light)![MCP](../images/screenshots/dark/admin-admin-audit-mcp-dark.webp#only-dark)

- **The figures**: calls, failed calls, calls that waited for a person, the success rate (without the calls that waited), the average time, people, tools used, and the share of answers that got descriptions and rules from the catalog.
- **Activity**: the calls of each day or hour that worked, waited or failed. Selecting a bar offers its calls in **Events**, for exactly that day or hour.
- **Failures** and **Recent Errors**: why calls failed, by reason, tool, source or persona, and the newest ones.
- **Who uses it** and **Tools and time**: users, personas, kinds of tool, tools, how long calls took, and the days and hours with the most calls.
- **Knowledge**: the insights by category and those that wait for review.

A number leads to the events behind it, with the same time and filter.

## API Gateway

Requests to and from connected APIs.

![API Gateway](../images/screenshots/light/admin-admin-audit-apigateway-light.webp#only-light)![API Gateway](../images/screenshots/dark/admin-admin-audit-apigateway-dark.webp#only-dark)

The first level covers all connections. Selecting a connection shows its endpoints, and selecting an endpoint shows only that one; the line above the numbers leads back. A connection adds how long its answers took. **See the calls** opens the recorded calls of the connection, and **Open the connection** its settings.

**By Persona** shows whose calls caused the requests, over all connections and within one. It tells a program that sends data all day from the people who share the connection. A request the platform could not attribute, or one recorded before the persona was kept, is **Not known**. The number of personas bounds the label, not the number of people. See [Observability](../server/observability.md#exposed-metrics).

These numbers come from the metrics server. Without one, the tab says that none is set up.

## Health

Every running copy of the platform, and what it depends on.

![Health](../images/screenshots/light/admin-admin-audit-health-light.webp#only-light)![Health](../images/screenshots/dark/admin-admin-audit-health-dark.webp#only-dark)

**What it depends on** lists the database, the query engine, the file storage, the sign-in and the preview images. Every copy asks each of them about once a minute. One that does not answer says since when, and what does not work until it does.

**Running copies** says how long each has run, its version, how much of its processor and memory it uses, and how many calls it answers now. One that is almost out of memory, or restarted within the last ten minutes, is marked and stands first. **Show how it changed** draws its processor and memory over the chosen time. The copies are known only with a metrics server; the rest of the tab needs none.

### Site traffic by copy

One row for each copy that answered a request to a site, across all sites, in the chosen time (#3046): the requests, the server errors, and how long half, 19 of 20 and 99 of 100 answers took. **Slowest** marks a copy whose slow answers took at least twice as long as those of the others. The copies that no longer run are one row, **Earlier copies**. Calls of tools and APIs are not counted.

The platform records these numbers itself, so they need no metrics server (see [Traffic](../server/sites.md#traffic)). When site traffic is not recorded, the part says so and links to **Settings > Sites**.

## Indexing

Whether search covers everything, and what could not be indexed. An item that is not indexed is still found when the words match, but not by meaning.

![Indexing](../images/screenshots/light/admin-admin-audit-indexing-light.webp#only-light)![Indexing](../images/screenshots/dark/admin-admin-audit-indexing-dark.webp#only-dark)

Every kind of content uses the same queue (`index_jobs`). A save puts the item in it, so new content is normally indexed within seconds.

- **Could not be indexed**: the items that failed, by reason, with how often each was tried and when the next try is. **Try again** starts one now, **Try all again** all with that reason. An item leaves the list when it is indexed. One that will never be indexed, such as what is left of something deleted, can be taken off the list.
- **What is indexed**: each kind of content with how much of it is indexed. **Index the missing** starts what is left. A kind reads 100% only when nothing is missing.
- **Being indexed now**: the items in work, how long, and those that failed and are tried again.
- **How resources are searched**: how many files are found by their contents, by their details only, or not at all, and **Apply the rules again** after the rules changed (see [Settings](admin-settings.md#content)).
- **How much and how fast**: the runs that ended and how long one took. The platform counts them from the runs it keeps, so they need no metrics server and go back only as far as runs are kept. Selecting a bar offers to show the runs of that time in the list below.
- **Runs and callers**: **Every run** is a list with search and filters by kind, result, why it failed, why it ran and when. A run leads to the item it was for, and its menu narrows the list to that item. **Top Callers** shows whose calls are recorded most. A program that signs in with a key and calls all day fills the index; marking its persona as a service account stops that and removes the records already written (see [Excluding an automated caller](../server/configuration.md#excluding-an-automated-caller)).

## Events

Every call of a tool and every change that the platform recorded, one by one, the newest first. How long they are kept stands above the list.

![Events](../images/screenshots/light/admin-admin-audit-events-light.webp#only-light)![Events](../images/screenshots/dark/admin-admin-audit-events-dark.webp#only-dark)

The search looks through people, tools, connections, personas, purposes and error texts. The filters are **When**, **Result**, **Person**, **Tool**, **Connection** and **Kind of failure**, with more under **More filters**. **Views** keeps a search and its filters under a name.

- **Result** is **Worked**, **Failed** or **Waited**. A call that waited needed a person to approve it first, or was only recorded by a planned run. Nothing ran.
- **Person** names [who made the call](../server/audit.md#who-made-the-call): a person, or a key or an automation by its own name.
- **Purpose, or why it failed** is the one sentence the assistant gave for the call. It is empty when none was given: the tool is outside the [gated set](../server/configuration.md#purpose-configuration), or the caller cannot give one.

An event opens beside the list, at an address of its own. It shows how the call went and why it failed, what was sent, who made it, its session and the technical details. **Run again in "Try it"** opens the tool with the same values. A call to a connection that [does not keep its call arguments](../server/api-gateway.md#keep-call-arguments) says so, and cannot be run again.

![Event](../images/screenshots/light/admin-admin-audit-event-detail-light.webp#only-light)![Event](../images/screenshots/dark/admin-admin-audit-event-detail-dark.webp#only-dark)

**Export** saves every event that the search and the filters match, not only the page on the screen, as CSV (without what was sent) or JSON (with it). One file holds at most 10,000: when more match, it holds the newest, and the question says so before. The export is an event of its own, `audit.export_events`. See [Export audit events](../server/admin-api.md#export-audit-events).

## Delivery history

Emails and messages to channels, and whether they were sent (`/portal/admin/audit/delivery`).

![Delivery history](../images/screenshots/light/admin-admin-audit-delivery-light.webp#only-light)![Delivery history](../images/screenshots/dark/admin-admin-audit-delivery-dark.webp#only-dark)

Each message has its subject, whom it went to, its kind, its status (**Waiting**, **Sending**, **Sent** or **Failed**) and what happened: on which try it was sent, when the next try is, or why it was not sent. The filters are **When**, **Status**, **To**, **Kind**, **Why it was not sent** and **Channel**. When many messages were not sent for the same reason, a note above the list says so, with a link to the setting to check.

A message opens beside the list with the reason in words, what was kept of the error, and how often it was tried. **Send again** is offered for one that was not sent, for chosen ones, and for all with the same reason, after a question that says to whom they go. The text of a message is not shown.

**Sent** means that the mail server took it. Whether it reached the mailbox, the platform does not see. A person with an account has every message in their Inbox whatever happened to the email (#2906). A message kept for the Inbox alone, because its recipient turned that kind of email off, was never sent and is not listed.

It is recent history, not an archive: messages to channels are kept for 30 days, messages to people for `notifications.inbox_retention_days` (90 by default), and an email that is not sent within 7 days is given up. **Admin > Settings > Channels** links each channel to its own history. See [Email Notifications](../server/notifications.md) for how messages are sent.

## Old addresses

The tabs used to be named after a `#`, as in `/portal/admin/audit#delivery`. Those links still open the right tab.
