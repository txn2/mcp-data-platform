---
description: "Automations in the portal: what each one does and whether it works, when it runs, running it with your own values, and changing its code, handlers and access."
---

# Automations

An automation is a small program that does a task for you: at set times, when someone sends a form, when another system calls, or when you start it. In code and in the tools of your assistant it is called a script. This page describes the **Automations** section of the portal; [Scripts](../scripts/running.md) describes how they run.

![Automations](../images/screenshots/light/user-scripts-light.webp#only-light)![Automations](../images/screenshots/dark/user-scripts-dark.webp#only-dark)

The list says for each automation what starts it, how its last run went, whose it is and when it was changed. **Yours**, **All** and **Need attention** choose what is listed; an automation needs attention when it cannot run, or when its last run failed and nobody has looked at it. The search and the filters (what starts it, owner, status, project, category, tag and attributes) work on all automations, and what you chose stays in the address. The menu of a row runs an automation, pauses its schedule, opens the failed run or marks it as looked at. Select several rows to do this for all of them.

![No automations yet](../images/screenshots/light/user-scripts-empty-light.webp#only-light)![No automations yet](../images/screenshots/dark/user-scripts-empty-dark.webp#only-dark)

**New automation** starts from an empty script, a template that the vendor of a connected system offers, or a copy of an automation you can read. You can also ask your AI assistant to write one.

!!! note "Who can write automations"
    Creating an automation and changing its code, names, owner and handlers needs the tool `manage_script` in your persona. Administrators always can. Without it you can still read, run, describe, turn off, share and delete the automations you own, and the portal does not offer the rest.

## Schedules

**Schedules** shows when automations run, on a timeline of a day, a week or three months, or as a list. Past runs are drawn with their result, planned ones without. The timeline has three parts, **At set times**, **Every few hours** and **Every few minutes**, and each can be folded (#3646). When five or more automations with a set time start at the same minute, a line above it names the minute, and its button shows only those (#3645). A schedule is changed, paused or removed from its row.

![Schedules](../images/screenshots/light/user-scripts-schedules-light.webp#only-light)![Schedules](../images/screenshots/dark/user-scripts-schedules-dark.webp#only-dark)

## Runs

Each time an automation starts is one run. **Runs** lists them with the result, the reason of a failure, how long they took and what started them. Several failures can be marked as looked at with one note, and several runs can be stopped. Administrators also have charts: runs over time, the automations that failed most often, and planned runs that did not start.

![Runs](../images/screenshots/light/user-scripts-runs-light.webp#only-light)![Runs](../images/screenshots/dark/user-scripts-runs-dark.webp#only-dark)

## One automation

The page opens on **Flow**: what starts the automation, its steps in the order they run, and what each step reads, writes or sends. The steps come from the code, in the words of its comments, and nothing has to be drawn. A long automation is grouped in stages. **Show all steps** opens them all.

![One automation](../images/screenshots/light/user-script-detail-light.webp#only-light)![One automation](../images/screenshots/dark/user-script-detail-dark.webp#only-dark)

A failed last run, a version that waits for approval and anything else that needs attention are shown above the steps. The step that failed is marked, and the steps after it say that the last run did not reach them. Select a step to see what it does, its last runs and, with **Show the code**, its lines. On a phone the steps are a list.

![A failed run on the steps](../images/screenshots/light/user-script-flow-run-light.webp#only-light)![A failed run on the steps](../images/screenshots/dark/user-script-flow-run-dark.webp#only-dark)

An automation without steps says so. A library has no flow, and its page opens on **Overview**.

**Overview** has the last run, the next run, the newest files, the description, the latest changes and the values the automation asks for.

**Run now** starts it once. When it asks for values, **Run…** opens a form with a field for each: a date, a choice, a connection you can use. The first value of each field is the usual one. The run appears at once, and **Follow the run** opens it.

**What changed** has the last three versions in the words of the person who saved them.

![What changed](../images/screenshots/light/user-script-changes-light.webp#only-light)![What changed](../images/screenshots/dark/user-script-changes-dark.webp#only-dark)

**Edit** in About changes the name people see, the description, the category and the tags. This does not change what the automation does and makes nothing wait for approval.

![Editing the description](../images/screenshots/light/user-script-documentation-light.webp#only-light)![Editing the description](../images/screenshots/dark/user-script-documentation-dark.webp#only-dark)

**Rename…** changes the name in code and links. Before you save, the window says what changes, what does not change, and where the old name is still used. A library keeps its name in code while automations load it.

An automation's [attributes](../server/attributes.md), such as a billing code, are in their own card. Setting them saves no new version.

## Handlers

What starts an automation by itself is called a handler. **Handlers** lists them in groups: at fixed times, from outside, when a file changes, when something happens in a project, and on calls to a connection. Each has a switch, and opens in its place to show its settings, how it was used and its failures.

- A **schedule** starts it at set times.
- An **endpoint** answers requests at `/endpoints/<name>`, and a **form** is a page that people fill in. See [Endpoints](../scripts/endpoints.md).
- A **webhook** starts it for each event of a source. If events arrived and started nothing, the row says how many and why.
- A **data event** starts it for each new version of a file.
- A **project event** starts it for what happens in a project: an item becomes Blocked, an entry is added, a budget reaches its percentage. Choose the project, what has to happen, and conditions such as the state or the logbook. You may add one for a project that you lead. When it stops because whoever added it no longer leads this project, the row says so.
- A **policy**, a **transform** and a **watch** work on calls that people make on a connection. See [Call handlers](../scripts/call-handlers.md).

**Add handler…** offers the kinds you may add, and says why not the others. An automation has at most 20 of each kind. Before a handler is turned off or deleted, the portal says what stops: without a policy, calls go through that it would stop. Both can be undone.

A policy, a transform or a watch can be tried on the calls of the last days before it is saved. Its code then runs with your rights and can read what you can read, also when nobody has approved that version yet. Nothing is sent.

When somebody saves a newer version while you decide about one, nothing is approved. The portal shows what the newer version changed, and you decide again.

### A schedule

Choose how often it runs, the time and the time zone. The sheet says it in words, shows the next five runs, and names other automations that start at the same minute. **Cron** takes a cron expression. A schedule can end after a day that you choose, and has its own values for each run: a date can follow the day of the run.

A paused schedule continues when you resume it. If a run was due in between, the portal asks first, because the automation then runs once at once. A schedule that has started runs is paused and not deleted, because its runs name it.

![A paused schedule](../images/screenshots/light/user-script-schedule-paused-light.webp#only-light)![A paused schedule](../images/screenshots/dark/user-script-schedule-paused-dark.webp#only-dark)

## Submissions

An automation with a form has **Submissions**: what people sent, newest first, with search and a filter for the time. One submission shows its questions and answers. An encrypted answer is shown only when you ask for it, and the audit log records that. **Export…** makes an Excel or CSV file with the same search.

## Code

**Source** shows the version that runs. **Edit** lets you change it; what you typed is kept in this browser until you save or discard it. **Check** looks for mistakes and runs the tests, and saves nothing. The result stands beside the code, and its lines lead to the place in the code.

![The source](../images/screenshots/light/user-script-source-light.webp#only-light)![The source](../images/screenshots/dark/user-script-source-dark.webp#only-dark)

**Try…** runs the code that is on the screen once, with your rights and real data. It stops before the first step that would write, unless you choose **Write data**.

![The result of a try](../images/screenshots/light/user-script-dry-run-light.webp#only-light)![The result of a try](../images/screenshots/dark/user-script-dry-run-dark.webp#only-dark)

**Save** makes the next version, which runs from then on. If the result differs from the last runs, the portal shows the differences and asks you to describe the change. If somebody saved first, nothing is overwritten: you see whose version it is, and choose which text becomes the next one.

**Tests** has the tests of the version, what each one checks, and the lines that no test reaches.

**Versions** lists every version with who saved it, when, and what it changed. Open one to read its code or to compare it with another.

![Versions](../images/screenshots/light/user-script-versions-light.webp#only-light)![Versions](../images/screenshots/dark/user-script-versions-dark.webp#only-dark)

![What a version changed](../images/screenshots/light/user-script-compare-light.webp#only-light)![What a version changed](../images/screenshots/dark/user-script-compare-dark.webp#only-dark)

**Restore this version…** saves the old code as a new version. The versions in between are kept.

**Libraries** lists the shared functions the code loads. An automation keeps the version of a library it uses until somebody changes it. **Use a newer version…** shows which functions changed, and saves the change as a new version. A library has **Used by** with the automations that load it.

## Runs of one automation

**Runs** has every run of this automation, with how many worked and how long it usually takes.

![The runs of an automation](../images/screenshots/light/user-script-runs-light.webp#only-light)![The runs of an automation](../images/screenshots/dark/user-script-runs-dark.webp#only-dark)

One run says in plain words what became of it. A failed one says what failed, at which line, and what to do; it has the error of the code as text, and what was written until then. **Run again…** opens the form with the values of that run. A value that holds a secret is not shown and is typed again. **Mark as looked at…** takes a note for the next person.

![One run](../images/screenshots/light/user-script-run-log-light.webp#only-light)![One run](../images/screenshots/dark/user-script-run-log-dark.webp#only-dark)

Everyone who is signed in can see that a run happened and how it ended. What it was given, printed and wrote is for the owner, administrators and the person who started it.

**If a run is still going when the next one starts** decides whether both run at the same time, the new one waits, or it is skipped.

## Files and memory

**Files** lists every asset, resource and collection that the automation has written, across all runs. A file that was deleted stays listed.

![The files of an automation](../images/screenshots/light/user-script-produced-light.webp#only-light)![The files of an automation](../images/screenshots/dark/user-script-produced-dark.webp#only-dark)

**Memory between runs** is what the automation keeps for its next run, such as the last order it has read. You can change it value by value or as text, clear it, and put back what was there before the last change by hand. If a run saved it while you were editing, you see both and choose.

![The memory of an automation](../images/screenshots/light/user-script-state-light.webp#only-light)![The memory of an automation](../images/screenshots/dark/user-script-state-dark.webp#only-dark)

## Access, owner and deleting

**Access** says who can run the automation. Give access to personas, API keys and roles: they can run it and see everything about the runs they started, and cannot change it. Each run works with the access of the person who last saved the automation.

An administrator can give an automation to another owner. The window says what changes for both, and asks whether the files go too.

**Delete…** lists what goes: the code with all versions, the runs, what starts it and its memory. Files that it wrote stay. You type its name to confirm, and this cannot be undone. To stop an automation for a while, use **Turn off…** instead. A library cannot be deleted while automations use it.

![Deleting an automation](../images/screenshots/light/user-script-delete-light.webp#only-light)![Deleting an automation](../images/screenshots/dark/user-script-delete-dark.webp#only-dark)

## Asking your assistant

Ask "which automations do I have" or "did the daily report run", and the assistant answers from `manage_script` (`list`, `runs`, `get_run`), or from `search` and `fetch`. Ask it to "run this every Monday", and it writes the automation and adds the schedule. The questions of the run form are changed by the assistant only.
