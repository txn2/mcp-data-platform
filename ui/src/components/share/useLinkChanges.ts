import { useState } from "react";

import type { Share } from "@/api/portal/types";
import type { ConfirmDialogProps } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { sayDay } from "@/lib/accessDay";
import { useShareFrame } from "./frame";
import type { LinkChange } from "./GeneralAccess";
import type { Editing } from "./LinkSettings";
import { DEFAULT_LIFETIME, endOf, expiresIn, generalMode, MODES, type GeneralMode, type LinkEnd } from "./model";
import { because } from "./usePeopleChanges";
import type { ShareState } from "./useShare";

/** A question asked before something that cannot be put back. */
export type ShareQuestion = Pick<ConfirmDialogProps, "title" | "description" | "confirmLabel" | "cancelLabel" | "busyLabel" | "destructive"> & { run: () => void | Promise<void> };

/** What a change to the link says once it is saved. */
function saidOf(c: LinkChange, was: GeneralMode): string {
  if (c.mode !== was) return `General access is now: ${MODES[c.mode].label}`;
  if (c.end) return `The link stops working ${sayDay(endOf(c.end, Date.now())!)}`;
  return c.banner ? "Notice saved" : "Notice removed";
}

/**
 * useLinkChanges is every change to the links of an item. Opening it to
 * anyone, and whatever takes a link away from people, asks first.
 */
export function useLinkChanges({ data, groups }: ShareState, ask: (q: ShareQuestion) => void) {
  const { leave } = useShareFrame();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [editing, setEditing] = useState<Editing>(null);
  const [askingPublic, setAskingPublic] = useState(false);
  const mode = generalMode(groups.link);
  const ended = groups.ended;

  async function save(c: LinkChange) {
    if (c.mode === "none") await data.removeLink();
    else {
      const start = c.mode === "public" && mode !== "public" ? DEFAULT_LIFETIME : undefined;
      await data.setLink({
        access_mode: c.mode,
        expires_in: c.end ? expiresIn(c.end, Date.now()) : start,
        ...(c.banner !== undefined && { notice_text: c.banner }),
        ...(c.showExpiry !== undefined && { hide_expiration: !c.showExpiry }),
      });
    }
    toast({ text: saidOf(c, mode) });
    setEditing(null);
  }

  async function now(work: () => Promise<unknown>) {
    setBusy(true);
    setFailure("");
    try {
      await work();
    } catch (e) {
      setFailure(because(e));
    } finally {
      setBusy(false);
    }
  }

  function choose(m: GeneralMode) {
    if (m === "public") return setAskingPublic(true);
    if (m === "none") {
      // Nobody can open a link that has ended, so putting it away takes nothing from anyone.
      if (ended) return void now(() => data.revoke(ended.id));
      return ask(offQuestion(groups.link, groups.posts.length + groups.otherLinks.length > 0, () => save({ mode: m })));
    }
    if (mode === "public") {
      return ask({
        title: "Ask people to sign in?",
        description: "People without an account here can no longer open this with the link. The link stays the same.",
        confirmLabel: "Ask for sign-in",
        busyLabel: "Saving…",
        run: () => save({ mode: m }),
      });
    }
    void now(() => save({ mode: m }));
  }

  const stop = (link: Share, where?: string) =>
    ask({
      title: where ? `Stop the link posted in ${where}?` : "Stop this older link?",
      description: `${where ? "The message stays in the channel, but its link stops working." : "Anyone still using it loses access."} It has been opened ${plural(link.access_count, "time")}. This cannot be undone.`,
      confirmLabel: "Stop the link",
      busyLabel: "Stopping…",
      destructive: true,
      run: async () => {
        await data.revoke(link.id);
        toast({ text: where ? `The link in ${where} stopped working` : "The older link stopped working" });
      },
    });

  return {
    mode, ended, busy, failure, editing, askingPublic, stop,
    link: groups.link ?? ended,
    shownMode: ended ? generalMode(ended) : mode,
    /** Cancel gives up what was typed. Going to the other editor asks first. */
    onEdit: (what: Editing) => (what === null ? setEditing(null) : leave(() => { setFailure(""); setEditing(what); })),
    onTurnOn: () => setAskingPublic(true),
    onMode: (m: GeneralMode) => leave(() => { setEditing(null); setFailure(""); choose(m); }),
    onChange: (c: LinkChange) => void now(() => save(c)),
    // A link that has ended is not in force, so this makes another: it keeps the notice.
    makePublic: (end: LinkEnd) => save({ mode: "public", end, ...(ended && { banner: ended.notice_text ?? "", showExpiry: !ended.hide_expiration }) }),
    closePublic: () => setAskingPublic(false),
  };
}

export type LinkChanges = ReturnType<typeof useLinkChanges>;

function offQuestion(link: Share | undefined, others: boolean, run: () => Promise<void>): ShareQuestion {
  return {
    title: "Stop the link working?",
    description: [
      `People who only have this link can no longer open this.${link?.access_count ? ` The link has been opened ${plural(link.access_count, "time")}.` : ""}`,
      "This link cannot be brought back; turning it on later makes a new one.",
      others && "Links posted to channels and older links keep working. You can stop them under More sharing settings.",
    ].filter(Boolean).join(" "),
    confirmLabel: "Stop the link",
    busyLabel: "Stopping…",
    destructive: true,
    run,
  };
}
