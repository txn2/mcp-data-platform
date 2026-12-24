import { useEffect, useRef, useState } from "react";

import type { Share } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { Scrolls } from "@/components/ui/scrolls";
import { TextAreaField } from "@/components/ui/text-field";
import { sayDay } from "@/lib/accessDay";
import { useGuard, useSend } from "./frame";
import type { LinkChange } from "./GeneralAccess";
import { LinkEndField } from "./LinkEndField";
import { MAX_BANNER, STOCK_NOTICE, type LinkEnd } from "./model";

const ROW = "flex min-w-0 items-center gap-3 px-3.5 py-2.5";

export type Editing = "end" | "notice" | null;

interface Props {
  link: Share;
  isPublic: boolean;
  /** The link has ended. It is kept in view, to be turned on again. */
  ended: boolean;
  busy: boolean;
  editing: Editing;
  onEdit: (what: Editing) => void;
  onChange: (change: LinkChange) => void;
  /** Opens a link that has ended to anyone again, which asks first. */
  onTurnOn: () => void;
}

/** LinkSettings is when the link ends, for one that anyone can open, and the notice above its page. */
export function LinkSettings(props: Props) {
  const { isPublic, editing } = props;
  const box = useRef<HTMLDivElement>(null);
  const was = useRef<Editing>(null);
  // The button that opened an editor is gone while it is open: the cursor goes in, and back.
  useEffect(() => {
    const [now, before] = [editing, was.current];
    was.current = editing;
    if (now) box.current?.querySelector<HTMLElement>("[data-edit] textarea, [data-edit] [role=combobox]")?.focus();
    else if (before) box.current?.querySelector<HTMLElement>(`[data-opens="${before}"]`)?.focus();
  }, [editing]);
  return (
    <div ref={box} data-testid="link-settings" className="divide-y rounded-md border">
      {isPublic && (editing === "end" ? <EndEditor {...props} /> : <EndRow {...props} />)}
      {editing === "notice" ? <NoticeEditor {...props} /> : <NoticeRow {...props} />}
    </div>
  );
}

function EndRow({ link, ended, onEdit, onTurnOn }: Props) {
  return (
    <div className={ROW}>
      <div className="min-w-0 flex-1">
        <div>{ended ? "Link stopped working" : "Link stops working"}</div>
        <div className="text-xs text-muted-foreground">{link.expires_at ? sayDay(link.expires_at) : "Never"}{ended && ". Nobody can open it now."}</div>
      </div>
      <Button type="button" variant="link" data-opens="end" onClick={() => (ended ? onTurnOn() : onEdit("end"))}>{ended ? "Turn back on" : "Change"}</Button>
    </div>
  );
}

function EndEditor({ busy, onEdit, onChange }: Props) {
  const [end, setEnd] = useState<LinkEnd>({ after: "168h", date: "" });
  useSend(() => onChange({ mode: "public", end }));
  return (
    <div data-edit className="grid min-w-0 gap-3 px-3.5 py-3">
      <LinkEndField value={end} onChange={setEnd} />
      <Buttons busy={busy} onCancel={() => onEdit(null)} />
    </div>
  );
}

function NoticeRow({ link, ended, onEdit }: Props) {
  if (ended) return null;
  return (
    <div className={ROW}>
      <div className="min-w-0 flex-1">
        <div>Notice on the shared page</div>
        <div className="truncate text-xs text-muted-foreground" data-testid="banner-text">{link.notice_text || "None"}</div>
      </div>
      <Button type="button" variant="link" data-opens="notice" aria-label={`${link.notice_text ? "Edit the" : "Add a"} notice on the shared page`} onClick={() => onEdit("notice")}>{link.notice_text ? "Edit" : "Add"}</Button>
    </div>
  );
}

function NoticeEditor({ link, isPublic, busy, onEdit, onChange }: Props) {
  const [text, setText] = useState(link.notice_text ?? "");
  const [show, setShow] = useState(!link.hide_expiration);
  const ends = isPublic && show && link.expires_at ? `This link stops working ${sayDay(link.expires_at)}.` : "";
  useGuard("Leave the notice unsaved?", "What you typed in the notice will be lost.", text.trim() !== (link.notice_text ?? ""), "Leave it");
  useSend(() => onChange({ mode: isPublic ? "public" : "authenticated", banner: text.trim(), showExpiry: show }));
  return (
    <div data-edit className="grid min-w-0 gap-3 px-3.5 py-3">
      <TextAreaField label="Notice on the shared page" help="Shown above the page to everyone who opens the link. Leave it empty for no notice." max={MAX_BANNER} value={text} onChange={setText} />
      <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => setText(STOCK_NOTICE)}>Use the confidential notice</Button>
      {isPublic && <CheckField label="Also show when the link stops working" value={show} onChange={setShow} />}
      {(text.trim() || ends) && (
        <div className="grid min-w-0 gap-1">
          <span className="text-xs text-muted-foreground">Readers will see</span>
          <Scrolls label="Readers will see" className="max-h-40 rounded-md border bg-muted px-3 py-2 whitespace-pre-wrap wrap-anywhere">{[text.trim(), ends].filter(Boolean).join("\n")}</Scrolls>
        </div>
      )}
      <Buttons busy={busy} onCancel={() => onEdit(null)} />
    </div>
  );
}

function Buttons({ busy, onCancel }: { busy: boolean; onCancel: () => void }) {
  return (
    <div className="flex justify-end gap-2">
      <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>Cancel</Button>
      <Button type="submit" busy={busy && "Saving…"}>Save</Button>
    </div>
  );
}
