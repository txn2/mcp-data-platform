import { useState } from "react";

import { ConfirmDialog, type ConfirmDialogProps } from "@/components/ConfirmDialog";
import { HelpDialog, type HelpDialogProps } from "@/components/HelpDialog";
import { PromptDialog, type PromptDialogProps } from "@/components/PromptDialog";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { nameInTitle } from "@/lib/question";
import { LONG_NAME, type GalleryEntry } from "../types";

const wait = () => new Promise<void>((done) => setTimeout(done, 600));
const USES = ["Weekly sales by store", "Returns by region", "Survey responses, December"];
const stores = (n: number) => Array.from({ length: n }, (_, i) => `Store ${String(i + 1).padStart(3, "0")} daily report`);
const LONGEST = `${LONG_NAME} ${LONG_NAME}`;

function Ask({ opener, fails = false, ...rest }: Omit<ConfirmDialogProps, "open" | "onOpenChange"> & { opener: string; fails?: boolean }) {
  const [open, setOpen] = useState(false);
  const run = async () => {
    await wait();
    if (fails) throw new Error("The collection could not be deleted: someone else is changing it right now. Nothing was deleted. Try again in a minute.");
    setOpen(false);
  };
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>{opener}</Button>
      <ConfirmDialog onConfirm={run} {...rest} open={open} onOpenChange={setOpen} />
    </>
  );
}

function Prompt({ opener, ...rest }: Omit<PromptDialogProps, "open" | "onOpenChange" | "onConfirm"> & { opener: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>{opener}</Button>
      <PromptDialog {...rest} open={open} onOpenChange={setOpen} onConfirm={async () => { await wait(); setOpen(false); }} />
    </>
  );
}

function NewFolder() {
  const [at, setAt] = useState<string | null>("top");
  return (
    <Prompt opener="New folder" title="New folder" confirmLabel="Create folder" fields={[{ name: "name", label: "Folder name", required: true, max: 100, placeholder: "Policies" }]}>
      <ListField label="Where" required value={at} onChange={setAt} options={[{ value: "top", label: "Top of Resources" }, { value: "pol", label: "Policies" }, { value: "hr", label: "Policies / People" }]} />
    </Prompt>
  );
}

function Help({ opener, ...rest }: Omit<HelpDialogProps, "open" | "onOpenChange"> & { opener: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>{opener}</Button>
      <HelpDialog {...rest} open={open} onOpenChange={setOpen} />
    </>
  );
}

const TRASH = "It moves to Trash, where you can restore it for 30 days. The assets in it are not deleted.";
const GONE = "Everything that reads through it stops working straight away. This cannot be undone.";
const USED = ["Returns by region", "Policies"];
const used = (v: string) => (USED.includes(v.trim()) ? `You already have a collection called ${v.trim()}. Choose another name.` : "");
const SHARING = [
  { title: "Who can open something", text: "A new asset is yours alone. People you add by name, and everyone with a persona you add, can open it from Shared with me." },
  { title: "View and edit", text: "Someone who can view can open it, save a copy and leave feedback. Someone who can edit can also change it, and each change is kept as a version you can go back to." },
  { title: "Links", text: "A link does not give access unless you choose that option. Anyone with the link means no sign-in at all, so it always has an end date." },
  { title: "Guests", text: "You can add someone who has no account by typing their email address. They will get an email with a link and can only view." },
  { title: "Collections", text: "Sharing a collection shares everything in it, including what you add later. Taking an asset out of the collection takes that access away." },
  { title: "Access requests", text: "Someone who opens a link they have no access to can ask you for it. You choose view or edit, or say no. They are told either way." },
  { title: "Stopping", text: "You can remove a person or stop a link at any time. It works straight away. Copies people have already downloaded stay with them." },
];

export const confirm: GalleryEntry = {
  id: "confirm",
  title: "Confirmation and help",
  covers: [],
  use: "Before something that loses work, reaches other people or cannot be undone. The title names the thing and the button repeats the action. Type the name only when something with content is gone for good.",
  avoid: "What can be undone is done at once, with Undo in the message after it. Help of a sentence or two goes under the field.",
  specimens: [
    {
      name: "Can be brought back, and one that is refused",
      show: () => (
        <>
          <Ask opener="Delete a collection" title="Delete “Store reports”?" description={TRASH} confirmLabel="Delete collection" destructive />
          <Ask opener="Delete, refused" title="Delete “Store reports”?" description={TRASH} confirmLabel="Delete collection" destructive fails />
          <Ask opener="Delete, longest name" title={`Delete ${nameInTitle(LONGEST, "collection")}?`} name={LONGEST} description={TRASH} confirmLabel="Delete collection" destructive />
          <Ask opener="Turn on an automation" title="Turn on “Weekly sales”?" description="It runs every weekday at 7:00 AM and emails 14 people. You can turn it off at any time." confirmLabel="Turn on" busyLabel="Turning on…" />
        </>
      ),
    },
    {
      name: "Gone for good: the name is typed",
      show: () => (
        <>
          <Ask opener="Delete a connection" title="Delete “Store reports” permanently?" name="Store reports" typeName description={GONE} affected={{ label: "These stop working", items: USES }} confirmLabel="Delete connection" destructive />
          <Ask opener="Delete, 240 affected" title={`Delete ${nameInTitle(LONGEST, "connection")} permanently?`} name={LONGEST} typeName description={GONE} affected={{ label: "These stop working", items: stores(240) }} confirmLabel="Delete connection" destructive />
          <Ask opener="Delete, nothing affected" title="Delete “Q” permanently?" name="Q" typeName description="Nothing uses it right now. This cannot be undone." affected={{ label: "These stop working", items: [] }} confirmLabel="Delete connection" destructive />
        </>
      ),
    },
    {
      name: "Leaving with changes, and what cannot be done",
      show: () => (
        <>
          <Ask opener="Leave" title="Close without saving?" description="Your changes to this page will be lost." confirmLabel="Leave" cancelLabel="Keep editing" busyLabel="Leaving…" destructive />
          <Ask opener="Not possible" title="“Store reports” cannot be deleted yet" blocked description="Two applications still read from it. Change them to use another connection, then delete this one." affected={{ label: "Used by", items: USES.slice(0, 2) }} />
        </>
      ),
    },
    {
      name: "One field",
      show: () => (
        <>
          <Prompt opener="Rename" title="Rename collection" confirmLabel="Rename" fields={[{ name: "name", label: "Name", required: true, max: 255, defaultValue: "Store reports", help: "People see this name in lists and in links you share.", check: used }]} />
          <NewFolder />
        </>
      ),
    },
    {
      name: "Help",
      show: () => (
        <>
          <Help opener="Short help" title="Who can see a collection?" sections={[{ text: "Only you, until you share it. When you share a collection, people can open every asset in it, including ones you add later." }]} />
          <Help opener="Long help" title="How sharing works" sections={SHARING} />
        </>
      ),
    },
  ],
};
