import { useRecents, type LibraryItem, type LibraryKind } from "@/api/portal/hooks/library";
import { libraryItemPath } from "@/lib/libraryPath";
import { Row, Rows } from "../Part";
import { LIBRARY_ICONS, sayOpened } from "../words";
import type { Widget } from "./contract";
import { useWho } from "./library";

/** What a person opened last, of every kind they choose (#3658). */
export const recent: Widget<LibraryItem[]> = {
  useRead: ({ kinds, n }, on) => useRecents({ limit: Number(n), kinds: kinds as LibraryKind[], enabled: on }),
  count: (items) => items.length,
  none: "Items you open appear here.",
  Show: ({ data, onNavigate }) => {
    const who = useWho(data);
    return (
      <Rows>
        {data.map((it) => <Row key={`${it.kind}:${it.id}`} icon={LIBRARY_ICONS[it.kind]} name={it.name} line={sayOpened(it, who)} at={it.at} to={libraryItemPath(it)} onNavigate={onNavigate} />)}
      </Rows>
    );
  },
};
