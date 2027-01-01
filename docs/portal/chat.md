---
description: "Chat in the portal: the chat of each project, direct chats between people, who can read them, what an assistant does in them, and when a deleted message is erased."
---

# Chat

The page **Chat** has every chat you are in, the one somebody wrote in last first. There are two kinds:

- **A project's chat** (#3602). Every project has one. Everyone who can open the project reads it and writes in it, Viewers included, and nobody else does. It is also on the project's **Discussions** tab, under **Chat**, beside the topics.
- **A direct chat** (#3603). It is between two to eight people, and nobody else reads it, an administrator included.

A chat is for what is talked about now. What the team has to find later is better as a [topic](discussions.md) or a work item.

A chat opens at the first message that is new to you, under a line that says **New**, or at its end when they all fit on the screen. They count as read once the end of the chat has been on your screen for a moment; until then a button leads to those further down. A message appears at once for everyone who has the chat open. The number beside **Chat** in the navigation is how many messages you have not read, in the chats you are alerted about.

## Starting a direct chat

**New message** asks for the people. Any person with an account can be written to, except people of an external persona, who have no direct chats and are in no list of people. The same people always have the same chat: writing to them again opens it.

Nobody is added to a direct chat later. To bring in someone else, start a new one with them; they do not see the first. Somebody who no longer has an account, or whose persona becomes external, is out at once: they read nothing of it any longer, and the others keep what was said.

Messages, files and file names of a direct chat are encrypted where they are stored, with the key of the deployment (`ENCRYPTION_KEY`). A deployment without that key has no direct chats, and the page says so. Projects' chats work without it.

## Writing

A message has at most 20,000 characters and is Markdown. `@` names a person, `#` a work item. The paperclip attaches at most 20 files, and a picture is shown in the message.

- **React** and **Reply in a thread** appear when you point at a message, and on a phone are in its menu. A thread answers a message beside the chat rather than in it. A new reply in a thread you wrote in, or one that names you, is announced above the box where you write, and its thread says **New** until you open it.
- **Quote**, **Copy link** and **Copy text** are in the message's menu. A link opens only for people in the chat.
- **Mark as new from here** makes the later messages count as unread again.
- **Make a topic of it…**, in a project's chat, starts a topic with the message as its text.
- **Change** is for your own messages. A changed one says so, and the earlier text is not kept.
- **Delete…** is for your own messages, and for anybody's in the chat of a project you lead.

What you write without a connection is kept in the page and sent when there is one. Until then you can delete it.

The chat of an archived project is read and not written in.

## When a message is deleted

Its text and its files are gone at once for everyone in the chat; that somebody deleted a message stays visible. What is stored of it is erased when the [Trash](../server/configuration.md) period (`portal.deleted_retention_days`) is over. A backup made before that holds it until the backup is gone.

A file of a project's chat is in the project's Resources, in the folder `discussions/chat`. It can be opened there until it is erased with its message. One that somebody moved to another folder, or that another message or comment holds, is kept. A file of a direct chat is kept with the chat and has at most 25 MB. A file that was attached and never sent is deleted after a day.

## How long messages are kept

Without limit, unless the deployment sets `portal.chat_retention_days`. Then a message is removed after that many days, with its files, and **About this chat** says so. A message that started a thread with later replies stays as a deleted one until the last of them is removed.

## Finding something

The box above the list finds people, projects and the messages that have every word you type, in all of your chats. The platform's [search](../server/tools.md#search) finds the messages of projects' chats too, for those who can open the project and are shown Discussions, and leaves direct chats out. A search by an automation finds no messages.

**About this chat** shows who is in it, its files and the work items named in it.

## What you are told

**Alert me about**, in **About this chat**, is **Every message**, **Only when I am named** or **Nothing**, for each chat. A direct chat starts with every message, a project's with the ones that name you.

A message you did not see within a few seconds is in your [Inbox](feedback.md), one entry for each chat. If you have not read it after 15 minutes you get an email, unless **Chats** is set otherwise in [Settings](../server/notifications.md#user-notification-preferences). The entry, the email and the desktop alert say who wrote and where, and never what.

## Your assistant in your chats

Your assistant reads and writes the chats you are in, with [`manage_chat`](../server/tools.md#manage_chat) (#3605). What it sends stands there as yours, with the name of the assistant beside your own.

- It asks you before it writes to somebody you did not tell it to write to, and before it sends a file you did not name. Telling it once is enough: "answer Dana once the numbers are there" needs no second question.
- It can wait for an answer and go on with it. Two people's assistants can work something out this way. After 20 messages in a row from assistants the chat pauses until a person writes in it, or tells their assistant to go on.
- It is told to keep what a direct chat says out of memory, insights, knowledge pages and projects unless you ask for it. This is an instruction to the assistant and not a block.
- It works for as long as your session with it does. The platform starts no assistant when a message comes.

What a program sends with an API key you made for yourself is marked "sent with an API key". Automations, and API keys that somebody else made for a person, have no direct chats, and neither has a key that is older than the account of the person it is for. A script cannot read or write any chat.

## Who can read what

| | A project's chat | A direct chat |
|---|---|---|
| The people in it, and their own assistants | Yes | Yes |
| An administrator who is not in it | The chats of all projects, as they open all projects | No |
| An automation | No | No |
| The platform's search | Finds it for the people in it | No |
| An email, an Inbox entry, an alert | Who wrote, and where | Who wrote |
| The audit log | That a message was sent, by whom and in which chat | The same |
| Whoever holds the database without the key | The text | Who is in which chat and when, and how much; no text, file or file name |
| Whoever runs the server and holds the key | The text | They could decrypt it |

There is no export of a direct chat. An administrator's list of sent notifications shows that a person was told of one, without who wrote or which chat it is.

Messages are encrypted once, when they are written. After a [change of the key](../server/deployment.md) keep the old one in `ENCRYPTION_KEY_PREVIOUS` for as long as you want the earlier direct chats to open.

## The API

The routes are under `/api/v1/portal/chats` and answer the signed-in person's own chats. A chat the caller is not in answers 404, as one that does not exist. A bearer token of a person, and an API key they made for themselves, open what the person opens.
