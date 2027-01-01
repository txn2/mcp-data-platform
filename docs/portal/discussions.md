---
description: "The Discussions of a project: starting a topic, replying, marking the answer, closing, and who is told."
---

# Discussions

A project's **Discussions** tab holds its topics (#3597). A topic is a question or a proposal that belongs to the whole project and to no single work item or page: what to decide, how the team works, what the client said. What belongs to one work item, epic or page is written in the comments there.

Everyone who can open the project reads its topics, starts one and replies, Viewers included. Nobody else does: a topic is not found, listed, counted or told to a person off the team, and one taken off the team no longer has the topics in the Inbox. A person of an external persona is on no project, so they read none. The topics of a sub-project are read by those who can open the sub-project.

The tab shows how many topics are open, and is marked when one is new to you.

## The list

Pinned topics are first, then the ones somebody wrote in last. **Open** is shown first; **New to you**, **Yours** (the ones you started) and **Closed** are beside it, each with how many there are. The box finds the topics that have every word you type in their title, tags or messages. **Tag** narrows the list to the topics with a tag. What you choose is in the page's address, so a link shows someone else the same list.

A row shows who started the topic, how its first message begins, its tags, the last reply, and how many replies and files it has. **New** is on a topic with something you have not read.

## Starting a topic

**New topic** asks for a title of at most 200 characters and a message. Tags are optional, at most 10, and the ones used in the project are offered. The message is written as any other, with `@` for a person, `#` for a work item, pictures and files: see [Writing a message](feedback.md#writing-a-message). What you did not post is kept in your browser.

Files are kept in the project's Resources, in the folder `discussions`, and stay there when the topic is deleted. A Viewer can add files to a message and nowhere else.

## A topic's page

The first message is at the top and the replies follow, newest or oldest first as you choose. **Quote** in a message's menu puts it in your reply. The page has an address of its own, `/portal/projects/<id>/discussions/<topic>`, and so does every message, for **Copy link**.

Who started the topic, a Lead of the project and an administrator can:

- **Mark as the answer** a reply. It is then shown below the first message, and the topic is marked **Answered**. One reply is the answer; marking another replaces it.
- **Close topic**. A closed topic is read and found as before and takes no replies until somebody opens it again with **Reopen topic**.
- **Edit title and tags…**
- **Delete topic…**, with every reply, for everyone.

A Lead and an administrator also pin a topic to the top of the list. Each change can be undone for 10 minutes by whoever made it, a delete too.

You change and delete your own replies; a Lead deletes anybody's. The first message is changed by its author and is deleted only with the topic.

**Make a work item**, on the topic or in a message's menu, opens a new work item with the message as its text. It is for those who can change the project's work. The topic then names the work item and how it stands, under the message and beside the topic.

## Who is told

A new topic is told to everyone who chose **Every new topic** under **Notify me**, and to the people its message names. Leads are told of every new topic unless they choose otherwise; everyone else is told of the topics they take part in. A reply is told to everyone who wrote in the topic and to the people it names. Nobody is told that a topic was pinned, closed or answered.

A topic you take part in is in your [Inbox](feedback.md) with your other conversations, where you can read it and reply. Notices and emails are sent only to people who can open the project at that moment. Which of them are also emailed is set in [Settings](../server/notifications.md#user-notification-preferences) under Feedback and Mentions.

## For assistants

An assistant lists, reads, starts, answers, changes and deletes topics with `manage_feedback` and a `project_id`, as the person it works for: see [manage_feedback](../server/tools.md#manage_feedback). A topic it starts says that it was started with an assistant.
