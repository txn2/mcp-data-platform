import { FileBox, FolderPlus, Link, MessageSquare, Pencil, Share2, Trash2, Users } from "lucide-react";

import type { PromptDetail } from "@/api/prompts/types";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { toEdit, toPrompt, type Home, type Navigate } from "../parts/words";
import type { Doing } from "./Sheets";

function menuOf(p: PromptDetail, { set, onFeedback, onCopy }: { set: (doing: Doing) => void; onFeedback?: () => void; onCopy?: () => void }): Action[][] {
  const line = (id: string, label: string, icon: Action["icon"], onSelect: () => void): Action => ({ id, label, icon, onSelect });
  return [
    [line("link", "Copy the link", Link, () => copyLink(inBase(toPrompt(p.id)))), ...(onFeedback ? [line("feedback", "Give feedback…", MessageSquare, onFeedback)] : []), ...(onCopy ? [line("asset", "Save a copy as an asset", FileBox, onCopy)] : [])],
    [...(p.can.offer ? [line("offer", "Offer it to others…", Users, () => set("offer"))] : []), ...(p.system ? [] : [line("project", "Add to a project…", FolderPlus, () => set("project"))])],
  ];
}

/** What can be done with the prompt, as far as the reader may. */
export function PromptActions({ prompt: p, home, set, onCopy, onNavigate }: { prompt: PromptDetail; home: Home; set: (doing: Doing) => void; onCopy: () => void; onNavigate: Navigate }) {
  const { assets } = usePortalAccess();
  const menu = (onFeedback?: () => void) => <ActionMenu label="More for this prompt" groups={menuOf(p, { set, onFeedback, onCopy: assets === "own" ? onCopy : undefined })} destructive={p.can.edit ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => set("delete") }] : []} />;
  return (
    <>
      {p.can.edit && <Button type="button" variant="outline" onClick={() => onNavigate(toEdit(p.id, home))}><Pencil aria-hidden />Edit</Button>}
      {p.can.share && <Button type="button" variant="outline" onClick={() => set("share")}><Share2 aria-hidden />Share…</Button>}
      <FeedbackButton target={{ type: "prompt", id: p.id }} canModerate={p.mine}>{menu}</FeedbackButton>
    </>
  );
}
