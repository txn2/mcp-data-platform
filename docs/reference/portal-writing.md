# Writing for the Portal

How the portal speaks. Every label, help text, message and email in it follows this page, so that a person who has never seen the product can use it. The rules apply to people and to agents who write for it.

## Rules

1. **Name the thing, never “what …”.**
    - Before: “What your connections have, and what people wrote about it. Assistants read the same.”
    - After: “Tables and columns from every connection you can open, with their descriptions, owners and tags. Assistants use these descriptions too.”
2. **Say what happens, not how it works.**
    - Before: “Indexing runs when the platform has both a database and a configured embedding provider.”
    - After: “Search by meaning is not set up yet: an administrator has to connect a service for it. After that you see here which things can be found and which are still being prepared.”
3. **Begin with what the person wants to know.**
    - Before: “Not the portal’s own hostname or anything under the pages domain.”
    - After: “Type an address you own, such as stores.example.com.”
4. **Use the words of the person.**
    - Before: “Your account is not assigned to a persona.”
    - After: “You do not have access yet. Write to help@harbor.example.com.”
5. **Say what to do next.**
    - Before: “This script could not be loaded.”
    - After: “This automation could not be loaded. It may have been deleted, or it is not shared with you. Go to Automations.”
6. **Whole sentences, no riddles.**
    - Before: “That is a failure to reach it rather than an absence.”
    - After: “The table could not be reached just now. Try again.”
7. **The consequence comes before the button, not after.**
    - Before: “A site serves this folder, so everyone who can open that site can now open this zip.”
    - After: “Everyone who can open the site will be able to open this file.”
8. **No history.**
    - Before: “No longer offered. It stays until you choose another.”
    - After: “This choice is not in the list. Keep it, or choose another.”
9. **Nothing hidden behind a technical name.**
    - Before: “Adding the tool to tools.deny removes it from tools/list for every client.”
    - After: “If you hide it, no assistant is shown this tool. That does not take away the right to use it.”
10. **One word for one thing.**
    - Before: “automation”, “script” and “run” for the same job in one email
    - After: “automation” for the job, “run” for one time it ran

## Kinds of message

Each says these things, in this order.

| Kind | What it says |
|---|---|
| Help under a field | What to type, one example, and what will happen. |
| Nothing here yet | What will be here, and how to put the first one here. |
| Something went wrong | What did not work, whether anything is lost, and what to do. |
| You may not | What is missing, and who can help. |
| Asking before something is lost | The heading names the thing. The text says what goes and what stays. The button repeats the verb. |
| Before a risky setting | What will happen to whom, before it is turned on. |
| Set in the configuration file | Where it is set, and that this page cannot change it. |
| It worked | What is true now, in a few words, with Undo when it can be undone. |

Most fields need no help text: write one only where the name is not enough. Ask a question only when something is lost or other people are affected. Otherwise do it, and offer Undo.

## Buttons

A button is called the same on every page.

| Word | What it does | Not |
|---|---|---|
| Delete | It goes to Trash, or is gone for good. The question says which. | Destroy, purge |
| Remove | It leaves this list and goes on existing elsewhere. | Unlink, detach |
| New … | Starts something that was not there: New project. | Add new |
| Create … | Finishes what New started: Create project. | Submit, OK |
| Add | Something that exists comes into a list. | Attach, register |
| Save | What you changed is kept. | Apply, update |
| Discard changes | What you changed is thrown away. | Reset, revert |
| Cancel | Nothing happens, and you are back. | Abort, never mind |
| Close | A window or a panel goes away. Nothing in it changes. | Dismiss, hide |
| Turn off | It stops until someone turns it on. Then: Turn on. | Disable, deactivate |
| Pause | A schedule waits until someone resumes it. Then: Resume. | Suspend, snooze |
| Run | It works once, now. | Execute, trigger |
| Share | Other people can open it. | Grant |
| Revoke | An access or a key ends at once, for good. | Invalidate, kill |
| Approve | You say yes. The other answer is Decline. | Accept, reject |
| Release | The saved copy you choose becomes the one that people see. | Promote, deploy, publish to |
| Restore | It comes back as it was, from Trash or an older version. | Undelete, revert to |

States have one list too, `STATUSES` in `ui/src/lib/status.ts`: each is a shape and a word, never a color alone.

## Words

The first time one of these words stands on a page it can be pressed, and its sentence opens. The sentences live in `ui/src/lib/glossary.ts`; a page uses `<Word>` and writes none of its own.

| Word | What it is |
|---|---|
| Access key | A long password for a program. The program can do what the key allows, so keep it secret. |
| API | A way for one program to ask another for something. Weather, payments and shipping offer one. |
| Application | A tool with its own pages that your team built here, such as a shift planner. |
| Approval | A yes from someone else that a change needs before it happens. |
| Asset | Something finished that you or an assistant made here: a report, a chart, a page. |
| Assistant | The AI program you talk to, such as Claude. Here it can do only what you are allowed to do. |
| Automation | A job that runs by itself: at a set time, or when something happens. |
| Catalog | What each table and column means, and who can answer questions about it. |
| Collection | Several things put together under one name, in an order you choose. |
| Connection | The saved way into another system, such as a database, with its address and its sign-in. |
| Domain | The address people type, such as stores.example.com. |
| Endpoint | An address that other programs call to start an automation and get its answer. |
| Environment | A separate copy of a site or an application. You try things in one, and people use the other. |
| Epic | A large piece of work, split into work items. |
| Handler | What starts an automation: a time, a new version of a file, a form, or a call from another program. |
| Insight | Something learned while working, written down so that someone can check it. After a yes it can be added to what everyone knows here. |
| Knowledge page | A page where your team writes down how things are done and what words mean. |
| Persona | A named set of permissions: which tools and connections someone can use. You can have more than one. |
| Project | A place for a team, with its work, its pages and its things. |
| Prompt | A saved instruction for an assistant that you can use again. |
| Reference | A short text that points to one thing here, such as mcp:asset:ast_7c1e. In something you share, it lets readers load that thing too. |
| Release | A saved copy of a site or an application at one moment. You choose which one people see, and can go back. |
| Resource | A file you put here so that people and assistants can use it. |
| Saved view | A list with its search and filters, saved under a name. |
| Scratch table | A table made from your own file, to ask questions of it together with other data. Everyone who can use its connection can read it. |
| Secret | A password or key that is stored here and never shown again. Automations can use it without seeing it. |
| Site | Web pages that you make and show here. |
| Tool | One thing an assistant can do here, such as search or run a query. |
| Webhook | An address where another system reports that something happened. |
| Work item | One thing to do, with someone who does it and a state. |
