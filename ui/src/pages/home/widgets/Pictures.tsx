import type { ReactNode } from "react";

import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import type { Go } from "./contract";

export interface PictureItem {
  key: string;
  name: string;
  line: ReactNode;
  to: string;
  /** Fills a frame of five to three. */
  picture: ReactNode;
}

/** Items as pictures with their name below, as many beside each other as fit. */
export function Pictures({ items, onNavigate }: { items: PictureItem[]; onNavigate: Go }) {
  return (
    <ul className="mt-2 grid grid-cols-[repeat(auto-fill,minmax(150px,1fr))] gap-3">
      {items.map(({ key, name, line, to, picture }) => (
        <li key={key} className="min-w-0">
          <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="group grid min-w-0 gap-1.5 rounded-md text-foreground outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring">
            <span className="relative block aspect-5/3 w-full overflow-hidden rounded-md border bg-background">{picture}</span>
            <span className="grid min-w-0">
              <bdi className="line-clamp-2 font-semibold wrap-anywhere group-hover:text-link group-hover:underline">{name}</bdi>
              <span className="text-sm text-muted-foreground wrap-anywhere">{line}</span>
            </span>
          </a>
        </li>
      ))}
    </ul>
  );
}
