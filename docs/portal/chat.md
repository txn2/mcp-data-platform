---
description: "Chat in the portal: General, a channel for each project, direct chats between people, who can read them, what an assistant does in them, and when a deleted message is erased."
---

# Chat

The page **Chat** lists your channels, and your direct messages below them. It opens at General. On a phone it opens at the list.

- **General** (#3768) is a channel that everyone with an account is in, except people of an external persona.
- **A project's channel** (#3602, #3768). Every project has one, and it is in your list when you are on the project's team, also when nobody has written in it yet. The team of a project is on its sub-projects too. Everyone who can open the project reads it and writes in it, Viewers included, and nobody else does. It is also on the project's **Discussions** tab, under **Chat**, beside the topics.
- **A direct message** (#3603) is between two to eight people, and nobody else reads it, an administrator included.

The channels keep their places: General, then the projects by name, each with its sub-projects under it. Two projects of one name side by side show their keys, or when each was created where the keys are the same too. A channel with something new is bold and has the number of new messages. Where one is out of sight, **More new messages** leads to it. Direct messages stand with the latest first. An administrator has the channels of the projects whose team they are on, and opens the others from the project.

A chat is for what is talked about now. What the team has to find later is better as a [topic](discussions.md) or a work item.

A chat opens at the first message that is new to you, under a line that says **New**, or at its end when they all fit on the screen. They count as read once the end of the chat has been on your screen for a moment; until then a button leads to those further down. A message appears at once for everyone who has the chat open. The number beside **Chat** in the navigation is how many messages you have not read, in the chats you are alerted about. What was said in General before you had an account does not count as new.

## Starting a direct chat

**New message** asks for the people. Any person with an account can be written to, except people of an external persona, who have no chats and are in no list of people. The same people always have the same chat: writing to them again opens it.

Nobody is added to a direct chat later. To bring in someone else, start a new one with them; they do not see the first. Somebody who no longer has an account, or whose persona becomes external, is out at once: they read nothing of it any longer, and the others keep what was said.

Messages, files and file names of a direct chat are encrypted where they are stored, with the key of the deployment (`ENCRYPTION_KEY`). A deployment without that key has no direct chats, and the page says so. The channels work without it.

## Writing

A message has at most 20,000 characters and is Markdown. `@` names a person, `#` a work item. The paperclip attaches at most 20 files, and a picture is shown in the message.

- **React** and **Reply in a thread** appear when you point at a message, and on a phone are in its menu. A thread answers a message beside the chat rather than in it. A new reply in a thread you wrote in, or one that names you, is announced above the box where you write, and its thread says **New** until you open it.
- **Quote**, **Copy link** and **Copy text** are in the message's menu. A link opens only for people in the chat.
- **Mark as new from here** makes the later messages count as unread again.
- **Make a topic of it…**, in a project's chat, starts a topic with the message as its text.
- **Change** is for your own messages. A changed one says so, and the earlier text is not kept.
- **Delete…** is for your own messages, and for anybody's in the channel of a project you lead. In General an administrator deletes anybody's.

What you write without a connection is kept in the page and sent when there is one. Until then you can delete it.

The channel of an archived project leaves the list. It is read in the project, and nobody writes in it.

## When a message is deleted

Its text and its files are gone at once for everyone in the chat; that somebody deleted a message stays visible. What is stored of it is erased when the [Trash](../server/configuration.md) period (`portal.deleted_retention_days`) is over. A backup made before that holds it until the backup is gone.

A file sent in a project's channel is in the project's Resources, in the folder `discussions/chat`, and one sent in General is in the Global library, in the folder `chat`. It can be opened there until it is erased with its message. One that somebody moved to another folder, or that another message or comment holds, is kept. A file of a direct chat is kept with the chat and has at most 25 MB. A file that was attached and never sent is deleted after a day.

## How long messages are kept

Without limit, unless the deployment sets `portal.chat_retention_days`. Then a message is removed after that many days, with its files, and **About this chat** says so. A message that started a thread with later replies stays as a deleted one until the last of them is removed.

## Finding something

The box above the list finds channels, people and the messages that have every word you type, in all of your chats. The platform's [search](../server/tools.md#search) finds the messages of projects' channels too, for those who can open the project and are shown Discussions, and leaves direct chats out. A search by an automation finds no messages.

**About this chat** shows who is in it, its files and the work items named in it.

## What you are told

**Alert me about**, in **About this chat**, is **Every message**, **Only when I am named** or **Nothing**, for each chat. A direct chat starts with every message, a channel with the ones that name you.

A message you did not see within a few seconds is in your [Inbox](feedback.md), one entry for each chat. If you have not read it after 15 minutes you get an email, unless **Chats** is set otherwise in [Settings](../server/notifications.md#user-notification-preferences). The entry, the email and the desktop alert say who wrote and where, and never what.

## Your assistant in your chats

Your assistant reads and writes the chats you are in, with [`manage_chat`](../server/tools.md#manage_chat) (#3605). What it sends stands there as yours, with the name of the assistant beside your own.

- At the start of a session it tells you who wrote to you, where and when, and not what (#3768): in direct messages, by naming you, or in a thread you wrote in. It does so in each new session until you have read it.
- It asks you before it writes to somebody you did not tell it to write to, and before it sends a file you did not name. Telling it once is enough: "answer Dana once the numbers are there" needs no second question.
- It can wait for an answer and go on with it. Two people's assistants can work something out this way. After 20 messages in a row from assistants the chat pauses until a person writes in it, or tells their assistant to go on.
- It is told to keep what a direct chat says out of memory, insights, knowledge pages and projects unless you ask for it. This is an instruction to the assistant and not a block.
- It works for as long as your session with it does. The platform starts no assistant when a message comes.

What a program sends with an API key you made for yourself is marked "sent with an API key". Automations, and API keys that somebody else made for a person, have no direct chats, and neither has a key that is older than the account of the person it is for. A script cannot read or write any chat.

## Who can read what

| | General | A project's channel | A direct chat |
|---|---|---|---|
| The people in it, and their own assistants | Yes, everyone with an account | Yes | Yes |
| An administrator who is not in it | Everyone is in it | The channels of all projects, as they open all projects | No |
| A person of an external persona | No | No | No |
| An automation | No | No | No |
| The platform's search | Finds it for everyone with an account who is shown Discussions | Finds it for the people in it | No |
| An email, an Inbox entry, an alert | Who wrote, and where | Who wrote, and where | Who wrote |
| The audit log | That a message was sent, by whom and in which chat | The same | The same |
| Whoever holds the database without the key | The text | The text | Who is in which chat and when, and how much; no text, file or file name |
| Whoever runs the server and holds the key | The text | The text | They could decrypt it |

There is no export of a direct chat. An administrator's list of sent notifications shows that a person was told of one, without who wrote or which chat it is.

Messages are encrypted once, when they are written. After a [change of the key](../server/deployment.md) keep the old one in `ENCRYPTION_KEY_PREVIOUS` for as long as you want the earlier direct chats to open.

## The API

The routes are under `/api/v1/portal/chats` and answer the signed-in person's own chats. General has the id `general`, and a project's channel the id of the project. `GET /senders` answers who wrote to the caller what they have not read. A chat the caller is not in answers 404, as one that does not exist. A bearer token of a person, and an API key they made for themselves, open what the person opens.
