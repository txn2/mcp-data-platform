import { useEffect, useState } from "react";

import { fileKindName } from "@/lib/fileKindName";
import { linkEnd, type LinkEnd } from "@/lib/linkEnd";

/** The file of a shared page, as internal/portal/shareview writes it. */
export interface SharedFile {
  contentType: string;
  sizeBytes: number;
  version?: number;
  tags?: string[];
  url: string;
  /** The text, when the page carries it. */
  content?: string;
  /** Text too long to be in the page: read from url. */
  text?: boolean;
}

export interface SharedCard {
  name: string;
  description?: string;
  contentType: string;
  url: string;
  picture?: string;
}

export interface SharedSection {
  title?: string;
  description?: string;
  items: SharedCard[];
  deleted?: number;
}

/** What a shared page is drawn from (#3529, #3530). */
export interface SharedPage {
  kind: "asset" | "item" | "collection";
  embedded?: boolean;
  name: string;
  description?: string;
  made: string;
  changed: string;
  sharedBy?: string;
  until?: string;
  notice?: string;
  guest?: boolean;
  signIn?: string;
  open?: string;
  portal: string;
  file?: SharedFile;
  item?: { section?: string; position: number; count: number; previous?: string; next?: string; back: string; backTo: string };
  collection?: { cardSize: "large" | "medium" | "small" | "none"; sections: SharedSection[] };
}

/** The first words of a text, for one that is folded. */
export function cut(text: string, most: number): string {
  if (text.length <= most) return text;
  return text.slice(0, most).replace(/[\s,;:]+\S*$/, "").replace(/[.,;:]+$/, "") + "…";
}

/** "Table", "Picture": the kind without the format it is kept in. */
export const kindOf = (contentType: string, name: string, content?: string): string =>
  fileKindName({ contentType, fileName: name, content }).replace(/ \(.*\)$/, "");

/** "Priya" of "Priya Shah", or what to say when nobody is named. */
export const firstName = (name?: string): string => name?.split(" ")[0] || "the person who shared it";

/** When the link ends, looked at every few seconds while someone reads. */
export function useLinkEnd(until?: string): LinkEnd {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    if (!until) return;
    const look = setInterval(() => setNow(new Date()), 5_000);
    return () => clearInterval(look);
  }, [until]);
  return linkEnd(until, now);
}

/** Every word has to be somewhere in the item. */
export function matches(query: string, card: SharedCard, section: string): boolean {
  const all = `${card.name} ${card.description ?? ""} ${kindOf(card.contentType, card.name)} ${section}`.toLowerCase();
  return query.trim().toLowerCase().split(/\s+/).every((word) => all.includes(word));
}
