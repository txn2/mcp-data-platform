---
description: "Attributes in the portal: filling them in on a project, a site or any other item, filtering and sorting lists by them, and finding all work with one value."
---

# Attributes

Attributes are details your deployment has chosen to keep about its work, such as a billing code, a client contact or a review date. They come in groups an administrator defines. A project holds them, and so can a site, an application, an automation, an asset, a collection, a file or folder in Resources, a knowledge page, a prompt, a connection and a webhook source (#3156, #3157).

This page is about using them in the portal. The types, who sees what, the agent tools and the routes are in [Attributes](../server/attributes.md).

## On an item's page

Each group has its own card, titled with the group's name. On a project the cards are on the **Details** tab, under **About this project**. On a site they are at the foot of the first tab. On an asset or a file they are in the side panel, with the other details.

If you can change the item, every attribute has a box of its own kind: a date, a list of options, an amount with its currency, several phone numbers that each carry a label. **Save** sends what you changed in that group and nothing else. A value that is not accepted is explained under its box, and what you typed stays there.

Under a value is who set it last and when, and a link to all work with it.

| You see | It means |
|---------|----------|
| **Missing** | The attribute is required and has no value. You can still save the rest |
| A lock | Only the people who manage the item see this attribute |
| *(retired)* after an option | The option is no longer offered. The item keeps it until you choose another |
| *Set to a connection you cannot see* | Someone chose a connection your persona does not reach |

If you can only read the item, the card lists the values. An attribute kept for managers is not shown or mentioned.

**Add attribute group** lists the groups this kind of item can take. **Remove group** takes one off. Its values are kept and come back with the group, unless you tick **Clear its values too**. A group marked On every project cannot be removed from a project.

A new project asks for the groups that are on every project. You can leave any of them empty.

## In lists

An attribute marked Show in lists is a column in the list of every kind that holds it, once something listed has a value. On a phone each value is a line on the item's card. The Projects list and a project's sub-project table can be sorted by any column that holds one value. An item with no value comes last either way.

The **Attributes** filter sits beside **Project** on every list. Find an attribute by name, choose how to match it, and select **Apply**. Each filter becomes a chip you can remove, and **Clear** removes them all. The filters are in the page's address, so a filtered list can be bookmarked and shared.

- A date or a number can be between two values, before, after, or exactly one. Leave one end of the range empty for "or more" and "or less".
- A choice can match any of several options.
- An email address, a phone number, a person and an attribute kept for managers are matched by their whole value. The address never shows it.

A list of sites also filters by a project's attributes. A site is found when it holds the value itself or when a project it is in does, and then the row says **Through** and the project's name. This is the same for every kind of item in a project. The Projects list shows the projects that hold the value themselves.

A filter you cannot use, for example from an address someone sent you, is explained in place of the list.

## All work with a value

Selecting a value anywhere opens the page of all work with it: the projects that hold it, everything linked to those projects, and every other item that holds it. The work is in sections by kind, and each item says why it is there: **Has the value**, or through which project. **Include sub-projects** adds the work of sub-projects, and **Kind** shows one kind at a time.

The page lists only what you can open.

## In search

The search page has the same **Attributes** filter beside its box. It works with words or without any. Items found by an attribute are under **Attributes**, each with its kind, the value that matched, and whether it is on the item itself or through a project. Words find attribute values as well, so a billing code typed in the box finds its projects.

## Defining groups

Administrators define groups in **Admin > Settings > Attributes**.

**New group** asks for a name, what the group is for, who sees new attributes in it, and the kinds of item it applies to, with who reads each kind. **On every project** puts it on all projects. Otherwise a Lead adds it where it fits. Taking a kind off a group says how many items of that kind hold values; they keep them, and the group no longer shows there.

**Add attribute** asks for a label, a type and what that type needs: a unit, a starting currency, whether it takes several values, or the options of a choice. The type cannot change once something holds a value. **Retire attribute** stops it being filled in, and what holds a value keeps it.

An option can have other spellings that mean the same. **Merge** turns one option into another everywhere it is held, and keeps its name as another spelling.

When a new name looks like one in use, you are asked whether it is one of those. **Use this one** opens it. **None of these: create it** keeps the new name.

Groups and attributes are put in order by dragging the handle beside their name. With the keyboard, press Space on the handle, move with the arrow keys, and press Space again. Every page shows them in that order.
