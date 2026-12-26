import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { changedSince, toastWithUndo } from "@/api/changes";
import { againViews, restoreView, saveView, useSaveView, useTrashView, useViewsOfAssets, type ViewRow } from "@/api/portal/hooks/viewList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { nameInTitle } from "@/lib/question";
import { plural } from "@/lib/values";
import { quoted } from "../parts/words";
import { copyOf, draftOf, newDraft } from "./viewDraft";
import { isShared, ViewForm, type ViewDraft } from "./ViewForm";
import { ViewShareSheet } from "./ViewShareSheet";

/** The window that is open over a view, or over the list of them. */
export type ViewDoing =
  | { what: "new" }
  | { what: "edit" | "filters" | "duplicate"; view: ViewRow; /** What the form starts with, where that is not the saved view. */ from?: ViewDraft }
  | { what: "share" | "delete" | "rename"; view: ViewRow };

interface Props {
  doing: ViewDoing;
  onClose: () => void;
  /** A view was made or changed. */
  onSaved: (view: ViewRow, made: boolean) => void;
  onDeleted?: () => void;
}

const startOf = (doing: ViewDoing): ViewDraft => {
  if (!("view" in doing)) return newDraft();
  const from = "from" in doing ? doing.from : undefined;
  return doing.what === "duplicate" ? copyOf(doing.view, from) : (from ?? draftOf(doing.view));
};

export function ViewWindow({ doing, onClose, onSaved, onDeleted }: Props) {
  switch (doing.what) {
    case "share": return <ViewShareSheet view={doing.view} onClose={onClose} />;
    case "delete": return <DeleteView view={doing.view} onClose={onClose} onDeleted={onDeleted} />;
    case "rename": return <RenameView view={doing.view} onClose={onClose} />;
    default: {
      const made = doing.what === "new" || doing.what === "duplicate";
      return <ViewForm mode={doing.what} start={startOf(doing)} view={"view" in doing ? doing.view : undefined} onClose={onClose} onSaved={(v) => onSaved(v, made)} />;
    }
  }
}

function whoLosesIt({ shared_with: s }: ViewRow): string {
  if (!s) return "";
  if (s.everyone) return "This view is shared with everyone who signs in. They will no longer be able to open it.";
  const who = [s.people && plural(s.people, "person", "people"), s.personas && plural(s.personas, "persona")].filter(Boolean).join(" and ");
  return who && `This view is shared with ${who}. They will no longer be able to open it.`;
}

function DeleteView({ view, onClose, onDeleted }: { view: ViewRow; onClose: () => void; onDeleted?: () => void }) {
  const qc = useQueryClient();
  const trash = useTrashView();
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={`Delete the view ${nameInTitle(view.name, "view")}?`}
      name={view.name}
      description={<div className="grid gap-2">{whoLosesIt(view) && <p><b>{whoLosesIt(view)}</b></p>}<p>The assets are not deleted. You can restore the view from Trash for 30 days.</p></div>}
      confirmLabel="Delete view"
      cancelLabel="Keep it"
      busyLabel="Deleting…"
      onConfirm={async () => {
        await trash.mutateAsync(view.id);
        toastWithUndo(`View ${quoted(view.name)} moved to Trash`, () => restoreView(view.id), () => againViews(qc), "View restored");
        onClose();
        onDeleted?.();
      }}
    />
  );
}

function RenameView({ view, onClose }: { view: ViewRow; onClose: () => void }) {
  const qc = useQueryClient();
  const save = useSaveView();
  const [name, setName] = useState(view.name);
  const [purpose, setPurpose] = useState(view.description);
  const { data: every = [] } = useViewsOfAssets();
  const taken = (text: string) => every.some((v) => v.mine && v.id !== view.id && v.name.toLowerCase() === text.trim().toLowerCase());
  const first = changedSince(save.error);
  const send = (over = false) => save.mutate({ id: view.id, name: name.trim(), description: purpose.trim(), since: over ? undefined : view.updated_at }, {
    onSuccess: () => {
      toastWithUndo("View renamed", () => saveView({ id: view.id, name: view.name, description: view.description }), () => againViews(qc));
      onClose();
    },
  });
  return (
    <Sheet
      open
      onClose={onClose}
      kind="small"
      title="Rename view"
      dirty={name !== view.name || purpose !== view.description}
      busy={save.isPending}
      failure={save.error && !save.isPending && (first
        ? <Note tone="warn" title={`${first.by || "Somebody else"} changed this view while you were editing.`}>Your changes are still here. Saving replaces theirs.<div><Button type="button" variant="link" className="px-0" onClick={() => send(true)}>Save mine</Button></div></Note>
        : <Note tone="error">The view was not saved. {save.error.message}</Note>)}
      onSubmit={() => send()}
      footer={<><Button type="button" variant="outline" disabled={save.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"}>Save</Button></>}
    >
      {isShared(view) && <p className="text-muted-foreground">Everyone who can open the view sees the new name.</p>}
      <TextField label="Name" required max={200} missing="Type a name for the view." check={(v) => (taken(v) ? "You already have a view with this name." : "")} value={name} onChange={setName} />
      <TextAreaField label="Purpose" rows={2} max={2000} help="Shown at the top of the view." value={purpose} onChange={setPurpose} />
    </Sheet>
  );
}
