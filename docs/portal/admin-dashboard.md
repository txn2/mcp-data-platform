---
description: "The admin Dashboard: what needs attention, and the MCP, API Gateway, Health, Indexing, Events and Delivery history tabs."
---

# Dashboard

The Dashboard is the first page of the administration. It shows current problems, when they started and where to fix them. Below that are six tabs: **MCP**, **API Gateway**, **Health**, **Indexing**, **Events** and **Delivery history**.

![Dashboard](../images/screenshots/light/admin-admin-dashboard-light.webp#only-light)![Dashboard](../images/screenshots/dark/admin-admin-dashboard-dark.webp#only-dark)

## Needs attention

The top of every tab lists current problems, such as a system that does not respond, a tool or a connection that fails, an instance of the platform that is almost out of memory, emails that cannot be sent, or items that could not be indexed. Each entry shows when it started, its effect and a link to the details. The related tab is marked too. Without problems, the page shows **No problems found**. **Check again** checks everything now, and the time of the last check is shown beside it.

## Time range

**1 hour**, **6 hours**, **24 hours**, **7 days** and **Custom** set the time range of a tab. It is part of the URL, so a link opens the same numbers. Each number is compared with the previous period of the same length, and a chart marks a day or hour that is not complete yet. **Table** shows the numbers of a chart as a table.

## MCP

Tool calls of people and assistants, and failures.

![MCP](../images/screenshots/light/admin-admin-audit-mcp-light.webp#only-light)![MCP](../images/screenshots/dark/admin-admin-audit-mcp-dark.webp#only-dark)

- **Key figures**: calls, failed calls, calls that waited for approval, the success rate (without the calls that waited), the average duration, people, tools used, and the share of responses with added descriptions and rules from the catalog.
- **Activity**: the successful, waiting and failed calls of each day or hour. Selecting a bar offers its calls in **Events**, for exactly that day or hour.
- **Failures** and **Recent Errors**: why calls failed, by reason, tool, source or persona, and the latest errors.
- **Who uses it** and **Tools and duration**: users, personas, types of tool, tools, how long calls took, and the days and hours with the most calls.
- **Knowledge**: the insights by category and those waiting for review.

A number leads to the events behind it, with the same time and filter.

## API Gateway

Requests to and from connected APIs.

![API Gateway](../images/screenshots/light/admin-admin-audit-apigateway-light.webp#only-light)![API Gateway](../images/screenshots/dark/admin-admin-audit-apigateway-dark.webp#only-dark)

The first level covers all connections. Selecting a connection shows its endpoints, and selecting an endpoint shows only that one; the line above the numbers leads back. The page of a connection also shows its response times. **View calls** opens the recorded calls of the connection, and **Open connection** its settings.

**By Persona** shows whose calls caused the requests, over all connections and within one. It tells a program that sends data all day from the people who share the connection. A request the platform could not attribute, or one recorded before the persona was stored, is **Unknown**. The number of personas bounds the label, not the number of people. See [Observability](../server/observability.md#exposed-metrics).

These numbers come from the metrics server. Without one, the tab says that no metrics server is configured.

## Health

Status of the servers and connected systems.

![Health](../images/screenshots/light/admin-admin-audit-health-light.webp#only-light)![Health](../images/screenshots/dark/admin-admin-audit-health-dark.webp#only-dark)

**Connected systems** lists the database, the query engine, the file storage, the sign-in and the preview images. Every instance checks each of them about once a minute. For a system that does not respond, the page shows since when, and what does not work.

**Instances** shows the uptime, the version, the processor and memory use, and the current calls of each instance. One that is almost out of memory, or restarted within the last ten minutes, is marked and listed first. **Show charts** shows its processor and memory over the selected time. Instances are shown only with a metrics server; the rest of the tab does not need one.

### Site traffic by instance

One row for each instance that responded to a request to a site, across all sites, in the selected time (#3046): the requests, the server errors, and the median, 95th and 99th percentile of the response times. **Slowest** marks an instance whose slow responses took at least twice as long as those of the others. Instances that no longer run are combined in one row, **Earlier instances**. Tool and API calls are not counted.

The platform records these numbers itself, so they need no metrics server (see [Traffic](../server/sites.md#traffic)). If site traffic is not recorded, the section says so and links to **Settings > Sites**.

## Indexing

Status of the search index, and items that could not be indexed. An item that is not indexed is still found when the words match, but not by meaning.

![Indexing](../images/screenshots/light/admin-admin-audit-indexing-light.webp#only-light)![Indexing](../images/screenshots/dark/admin-admin-audit-indexing-dark.webp#only-dark)

Every type of content uses the same queue (`index_jobs`). A save puts the item in it, so new content is normally indexed within seconds.

- **Not indexed**: the items that failed, by reason, with the number of attempts and the time of the next one. **Try again** starts one now, **Try all again** all with that reason. An item is removed from the list when it is indexed. An item that cannot be indexed, such as the remains of a deleted item, can be removed from the list.
- **Indexed content**: each type of content with the share that is indexed. **Index missing items** starts the rest. A type shows 100% only when nothing is missing.
- **Being indexed now**: the items being processed, for how long, and those that failed and are being retried.
- **Resource indexing**: how many files are found by their contents, by their details only, or not at all, and **Apply rules again…** after the rules changed (see [Settings](admin-settings.md#content)).
- **Number and duration**: the completed runs and their duration. They are counted from the stored runs, so they do not need a metrics server and cover only the time for which runs are kept. Selecting a bar offers to show the runs of that time in the list below.
- **Runs and callers**: **Every run** is a list with search and filters by type, result, error, trigger and time. A run links to its item, and its menu filters the list by that item. **Top Callers** shows whose calls are recorded most. A program that signs in with a key and calls all day fills the index; marking its persona as a service account stops that and removes the records already written (see [Excluding an automated caller](../server/configuration.md#excluding-an-automated-caller)).

## Events

All recorded tool calls and changes, the newest first. The list opens on the last 24 hours, which its time filter shows; remove the filter or choose another time to see more. A link to one session or one person shows all its events. How long events are kept is shown above the list.

![Events](../images/screenshots/light/admin-admin-audit-events-light.webp#only-light)![Events](../images/screenshots/dark/admin-admin-audit-events-dark.webp#only-dark)

The search looks through people, tools, connections, personas, purposes and error texts. The filters are **When**, **Result**, **Person**, **Tool**, **Connection** and **Error type**, with more under **More filters**. **Views** saves a search and its filters under a name.

- **Result** is **Successful**, **Failed** or **Waiting**. A waiting call required approval first, or was only recorded by a planned run. It was not run.
- **Person** names [who made the call](../server/audit.md#who-made-the-call): a person, or a key or an automation by its own name.
- **Purpose or error** is the one sentence the assistant gave for the call. It is empty when none was given: the tool is outside the [gated set](../server/configuration.md#purpose-configuration), or the caller cannot give one.

An event opens beside the list, at its own URL. It shows the result and the error, the request values, who made the call, its session and the technical details. **Open in "Try it"** opens the tool with the same values. A call to a connection that [does not keep its call arguments](../server/api-gateway.md#keep-call-arguments) says so, and cannot be run again.

![Event](../images/screenshots/light/admin-admin-audit-event-detail-light.webp#only-light)![Event](../images/screenshots/dark/admin-admin-audit-event-detail-dark.webp#only-dark)

**Export** saves every event that the search and the filters match, not only the page on the screen, as CSV (without what was sent) or JSON (with it). One file holds at most 10,000: when more match, it contains the newest, and the dialog says so before the export. The export is an event of its own, `audit.export_events`. See [Export audit events](../server/admin-api.md#export-audit-events).

## Delivery history

Emails and channel messages, and their delivery status (`/portal/admin/audit/delivery`).

![Delivery history](../images/screenshots/light/admin-admin-audit-delivery-light.webp#only-light)![Delivery history](../images/screenshots/dark/admin-admin-audit-delivery-dark.webp#only-dark)

Each message has its subject, recipient, type, status (**Waiting**, **Sending**, **Sent** or **Failed**) and details: on which attempt it was sent, when the next attempt is, or why it was not sent. The filters are **When**, **Status**, **To**, **Type**, **Reason for failure** and **Channel**. When many messages were not sent for the same reason, a note above the list says so, with a link to the related setting.

A message opens beside the list with the reason, the stored error message and the number of attempts. **Send again** is available for one message that was not sent, for selected ones, and for all with the same reason, after a confirmation that lists the recipients. The text of a message is not shown.

**Sent** means that the mail server accepted it. The platform cannot tell whether it reached the mailbox. A person with an account has every message in their Inbox whatever happened to the email (#2906). A message kept for the Inbox alone, because its recipient turned that kind of email off, was never sent and is not listed.

It is recent history, not an archive: messages to channels are kept for 30 days, messages to people for `notifications.inbox_retention_days` (90 by default), and an email that is not sent within 7 days is discarded. **Admin > Settings > Channels** links each channel to its own history. See [Email Notifications](../server/notifications.md) for how messages are sent.

## Old URLs

The tabs used to be named after a `#`, as in `/portal/admin/audit#delivery`. Those links still open the right tab.
