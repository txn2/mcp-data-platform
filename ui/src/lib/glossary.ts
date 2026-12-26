// The words a person has to know to use the portal, each with one sentence
// (#3266). A page explains a word with <Word>, and never writes a sentence of
// its own for it, so a word means the same thing everywhere. How to write for
// the portal: docs/reference/portal-writing.md, whose list is held to this one.

export const GLOSSARY = {
  "Access key": "A password that a program uses to sign in. Anyone who has the key can use it, so keep it secret.",
  "API": "An interface that programs use to exchange data, for example with a payment or shipping service.",
  "Application": "A custom tool with its own pages, such as a shift planner.",
  "Approval": "Permission from another person that a change needs before it is made.",
  "Asset": "A report, chart, page or other file created by you, an assistant or an automation.",
  "Assistant": "An AI program such as Claude. It has the same access as the person using it.",
  "Automation": "A task that runs on a schedule or when something happens.",
  "Catalog": "The list of all tables and columns, with their descriptions, owners and tags.",
  "Collection": "A group of assets that can be shared together.",
  "Connection": "The saved address and sign-in for another system, such as a database.",
  "Domain": "A web address, such as stores.example.com.",
  "Endpoint": "A web address that other programs call to run an automation and get the result.",
  "Environment": "A separate copy of a site or application, for example one for testing and one for production.",
  "Epic": "A large piece of work that is split into work items.",
  "Handler": "What starts an automation, such as a schedule, a new file version, a form or a request from another program.",
  "Insight": "A fact about your data that an assistant or a person suggested. After approval it is added to a page or the catalog.",
  "Knowledge page": "A page that documents how your business works. Assistants use it to answer questions.",
  "Persona": "A set of permissions that controls which tools and connections a person can use. A person can have more than one.",
  "Project": "A shared space for a team with work items, pages, files and other items.",
  "Prompt": "A saved instruction for an assistant that can be reused.",
  "Reference": "A link to an item in text form, such as mcp:asset:ast_7c1e. In a shared item, it also gives readers access to the linked item.",
  "Release": "A saved version of a site or application. You choose which release is live and can return to an earlier one.",
  "Resource": "An uploaded file that people and assistants can use.",
  "Saved view": "A saved combination of search and filters for a list.",
  "Scratch table": "A table created from a file, so that it can be queried together with other data. Everyone with access to its connection can read it.",
  "Secret": "A stored password or key that is never shown again. Automations can use it without revealing it.",
  "Site": "A website that is built and hosted here.",
  "Tool": "An action an assistant can perform, such as searching or running a query.",
  "Webhook": "A web address where another system sends events.",
  "Work item": "A task with an assignee and a status.",
} as const;

export type Term = keyof typeof GLOSSARY;
