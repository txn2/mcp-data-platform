import { useState } from "react";
import { Ban, Copy, GitBranch, Pencil, Trash2 } from "lucide-react";

import { ActionMenu, SplitButton } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { LONG_WORD, type GalleryEntry } from "../types";

function RunIt() {
  const [state, setState] = useState<"" | "busy" | "done">("");
  const run = () => {
    setState("busy");
    setTimeout(() => setState("done"), 1200);
    setTimeout(() => setState(""), 3400);
  };
  return (
    <Button onClick={run} busy={state === "busy" && "Releasing…"} done={state === "done" && "Released"}>
      Release to live
    </Button>
  );
}

function Split() {
  const [env, setEnv] = useState("staging");
  return (
    <SplitButton
      menuLabel="Release somewhere else"
      choices={{
        label: "Release to",
        value: env,
        onChange: setEnv,
        options: [
          { value: "staging", label: "staging", hint: "Only people who sign in" },
          { value: "live", label: "live", hint: "What visitors see" },
        ],
      }}
    >
      Release to {env}
    </SplitButton>
  );
}

const noop = () => {};

export const buttons: GalleryEntry = {
  id: "buttons",
  title: "Buttons and menus",
  covers: ["button", "hint", "action-menu", "dropdown-menu", "tooltip"],
  use: "One main button on a page or in a window, saying what will happen. Up to two others beside it. Everything else goes in the menu, with what deletes something last.",
  avoid: "A link that goes somewhere is not a button. Do not hide an action that is off for now: give it a reason. Hide what the person may never do.",
  specimens: [
    {
      name: "Kinds",
      show: () => (
        <>
          <Button>Save</Button>
          <Button variant="outline">Edit</Button>
          <Button variant="ghost">Show all</Button>
          <Button variant="destructive">Delete</Button>
          <Button variant="link">Open the log</Button>
          <Button variant="outline"><GitBranch aria-hidden />New branch</Button>
        </>
      ),
    },
    {
      name: "Off, with the reason",
      show: () => (
        <>
          <Button reason="Nothing has changed since the last release.">Release to live</Button>
          <Button variant="outline" reason="You changed nothing yet.">Save</Button>
          <IconButton label="Edit" reason="Only the owner can change this."><Pencil aria-hidden /></IconButton>
        </>
      ),
    },
    {
      name: "Running and done",
      show: () => (
        <>
          <RunIt />
          <Button busy="Saving…">Save</Button>
          <Button variant="outline" done="Copied">Copy link</Button>
        </>
      ),
    },
    {
      name: "Icon only",
      show: () => (
        <>
          <IconButton label="Copy the address"><Copy aria-hidden /></IconButton>
          <IconButton label="Copy the address" size="icon-sm"><Copy aria-hidden /></IconButton>
        </>
      ),
    },
    { name: "One action, several targets", show: () => <Split /> },
    {
      name: "Menu",
      show: () => (
        <ActionMenu
          label="More actions"
          variant="outline"
          heading="Store finder"
          groups={[
            [
              { id: "edit", label: "Edit", icon: Pencil, hint: "Name, description and owner", onSelect: noop },
              { id: "copy", label: "Copy link", icon: Copy, onSelect: noop },
            ],
            [{ id: "off", label: "Take offline", icon: Ban, hint: "Visitors see a message instead", onSelect: noop }],
          ]}
          destructive={[{ id: "delete", label: "Delete the site…", icon: Trash2, reason: "Wait until the release is done.", onSelect: noop }]}
        />
      ),
    },
    {
      name: "Long words",
      show: () => <Button wrap>Release to {LONG_WORD}</Button>,
    },
  ],
};
