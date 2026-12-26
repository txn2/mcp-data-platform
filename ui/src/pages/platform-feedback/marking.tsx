import { useState } from "react";
import { Ban, Calendar, Circle, CircleCheck } from "lucide-react";

import { sayBulk, toastWithUndo, undoChange } from "@/api/changes";
import { useMark, type Mark, type Post } from "@/api/admin/hooks/platformFeedback";
import type { Action } from "@/components/ui/action-menu";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { DeclineSheet, ShipSheet } from "./MarkSheets";

type Asking = { what: "done" | "declined"; posts: Post[] };

function sayMarked({ action, args = {} }: Mark, n: number): string {
  const said = { open: "open again", planned: "planned", done: `marked as shipped in ${(args.release ?? "").slice(0, 40)}`, declined: "declined" }[action];
  return n === 1 ? `The post is ${said}` : `${plural(n, "post")} are ${said}`;
}

/** The reasons end in a full stop, as sentences do. */
const bare = (reason: string) => reason.replace(/\.$/, "");

/** Deciding what happens to posts: what the menus offer, and the sheets that ask for a release or a reason. */
export function useMarking({ before, after }: { /** Told before posts change. */ before?: () => void; after?: () => void } = {}) {
  const mark = useMark();
  const [asking, setAsking] = useState<Asking | null>(null);

  const send = async (change: Mark) => {
    before?.();
    const done = await mark.mutateAsync(change);
    const skipped = done.skipped.map((s) => ({ ...s, reason: bare(s.reason) }));
    const text = skipped.length === 0 ? sayMarked(change, done.applied.length) : sayBulk({ ...done, skipped }, ["post", "posts"], "changed");
    toastWithUndo(text, done.undo && (() => undoChange(done.undo!)), () => mark.refresh());
    after?.();
  };
  // Nothing is asked for these two, so what went wrong is said where the answer would be.
  const now = (action: "planned" | "open", posts: Post[]) =>
    send({ action, ids: posts.map((p) => p.id) }).catch((e: unknown) => toast({ text: `${posts.length === 1 ? "The post was" : "The posts were"} not changed: ${whyNot(e)}` }));

  const actionsFor = (posts: Post[]): Action[] => {
    const all = (status: Post["status"], why: string) => (posts.length === 1 && posts[0]!.status === status ? why : undefined);
    return [
      { id: "planned", label: "Mark as planned", icon: Calendar, reason: all("planned", "It is planned already"), onSelect: () => void now("planned", posts) },
      { id: "done", label: "Mark as shipped…", icon: CircleCheck, onSelect: () => setAsking({ what: "done", posts }) },
      { id: "declined", label: "Decline…", icon: Ban, onSelect: () => setAsking({ what: "declined", posts }) },
      { id: "open", label: "Mark as open", icon: Circle, reason: all("open", "It is open already"), onSelect: () => void now("open", posts) },
    ];
  };

  const close = () => setAsking(null);
  const save = async (args: Mark["args"]) => {
    await send({ action: asking!.what, ids: asking!.posts.map((p) => p.id), args });
    close();
  };
  const Asks = asking?.what === "done" ? ShipSheet : DeclineSheet;
  return { actionsFor, busy: mark.isPending, sheet: asking && <Asks posts={asking.posts} onSave={save} onClose={close} /> };
}
