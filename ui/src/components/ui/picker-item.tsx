import { Hash, type LucideIcon } from "lucide-react";

import { pieces, type PickItem } from "@/lib/picker";
import { cn } from "@/lib/utils";
import { KindPicture, PersonPicture } from "./values";

/** The picture of one choice: a person's, or the sign of its kind. */
export function ItemPicture({ item, small, icon }: { item: PickItem; small?: boolean; icon?: LucideIcon }) {
  if (item.email !== undefined && !icon) {
    return <PersonPicture name={item.name === item.email ? undefined : item.name} email={item.email} size={small ? "small" : "large"} />;
  }
  const Sign = icon ?? item.icon ?? Hash;
  return small ? <Sign className="size-3.5 shrink-0" aria-hidden /> : <KindPicture icon={Sign} size="large" />;
}

/** A text with what was typed marked in it. */
export function Marked({ text, typed, starts }: { text: string; typed: string; starts?: boolean }) {
  return (
    <bdi>
      {pieces(text, typed, starts).map((p, i) => (p.hit ? <mark key={i} className="bg-selected font-semibold text-link">{p.text}</mark> : p.text))}
    </bdi>
  );
}

const SHORT = 32;
const SMALL = "text-xs text-muted-foreground";

interface WordsProps {
  item: PickItem;
  typed?: string;
  /** Wraps instead of being cut, with all there is to say about it. */
  whole?: boolean;
  /** Why it cannot be chosen: at the end of the line when it is short. */
  reason?: string;
}

/** One choice in a list: its name, what tells it apart, and why it cannot be chosen. */
export function ItemWords({ item, typed = "", whole = false, reason = "" }: WordsProps) {
  const cut = whole ? "wrap-anywhere" : "truncate";
  const long = reason.length > SHORT;
  return (
    <>
      <span className="grid min-w-0 flex-1">
        <span className={cut}><Marked text={item.name} typed={typed} /></span>
        <Detail item={item} typed={typed} className={cut} />
        {whole && item.more && <span className={cn(SMALL, "wrap-anywhere")}>{item.more}</span>}
        {long && <span className={cn(SMALL, "wrap-anywhere")}>{reason}</span>}
      </span>
      {reason && !long && <span className={cn(SMALL, "shrink-0 pl-2")}>{reason}</span>}
    </>
  );
}

function Detail({ item: { detail, mark }, typed, className }: { item: PickItem; typed: string; className: string }) {
  if (!detail && !mark) return null;
  return (
    <span className={cn(SMALL, className)}>
      {detail && <Marked text={detail} typed={typed} starts />}
      {detail && mark && " · "}
      {mark && <span>{mark}</span>}
    </span>
  );
}
