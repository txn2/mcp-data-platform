// The words a person has to know to use the portal, each with one sentence
// (#3266). A page explains a word with <Word>, and never writes a sentence of
// its own for it, so a word means the same thing everywhere. How to write for
// the portal: docs/reference/portal-writing.md, whose list is held to this one.

export const GLOSSARY = {
  "Access key": "A long password for a program. The program can do what the key allows, so keep it secret.",
  "API": "A way for one program to ask another for something. Weather, payments and shipping offer one.",
  "Application": "A tool with its own pages that your team built here, such as a shift planner.",
  "Approval": "A yes from someone else that a change needs before it happens.",
  "Asset": "Something finished that you or an assistant made here: a report, a chart, a page.",
  "Assistant": "The AI program you talk to, such as Claude. Here it can do only what you are allowed to do.",
  "Automation": "A job that runs by itself: at a set time, or when something happens.",
  "Catalog": "What each table and column means, and who can answer questions about it.",
  "Collection": "Several things put together under one name, in an order you choose.",
  "Connection": "The saved way into another system, such as a database, with its address and its sign-in.",
  "Domain": "The address people type, such as stores.example.com.",
  "Endpoint": "An address that other programs call to start an automation and get its answer.",
  "Environment": "A separate copy of a site or an application. You try things in one, and people use the other.",
  "Epic": "A large piece of work, split into work items.",
  "Handler": "What starts an automation: a time, a new version of a file, a form, or a call from another program.",
  "Insight": "Something learned while working, written down so that someone can check it. After a yes it can be added to what everyone knows here.",
  "Knowledge page": "A page where your team writes down how things are done and what words mean.",
  "Persona": "A named set of permissions: which tools and connections someone can use. You can have more than one.",
  "Project": "A place for a team, with its work, its pages and its things.",
  "Prompt": "A saved instruction for an assistant that you can use again.",
  "Reference": "A short text that points to one thing here, such as mcp:asset:ast_7c1e. In something you share, it lets readers load that thing too.",
  "Release": "A saved copy of a site or an application at one moment. You choose which one people see, and can go back.",
  "Resource": "A file you put here so that people and assistants can use it.",
  "Saved view": "A list with its search and filters, saved under a name.",
  "Scratch table": "A table made from your own file, to ask questions of it together with other data. Everyone who can use its connection can read it.",
  "Secret": "A password or key that is stored here and never shown again. Automations can use it without seeing it.",
  "Site": "Web pages that you make and show here.",
  "Tool": "One thing an assistant can do here, such as search or run a query.",
  "Webhook": "An address where another system reports that something happened.",
  "Work item": "One thing to do, with someone who does it and a state.",
} as const;

export type Term = keyof typeof GLOSSARY;
