import { useFavorites, type LibraryItem, type LibraryKind, type StarOrder } from "@/api/portal/hooks/library";
import { FAVORITES_PANEL, libraryItemPath } from "@/lib/libraryPath";
import { Row, Rows } from "../Part";
import { LIBRARY_ICONS, sayStarred } from "../words";
import type { Widget } from "./contract";
import { useWho } from "./library";

/** What a person marked with a star, of every kind they choose (#3659). */
export const favorites: Widget<LibraryItem[]> = {
  useRead: ({ kinds, sort, n }, on) => useFavorites({ limit: Number(n), kinds: kinds as LibraryKind[], sort: sort as StarOrder, enabled: on }),
  count: (items) => items.length,
  link: { label: "All favorites", to: FAVORITES_PANEL },
  none: "No favorites yet. Select the star next to an item to add it here.",
  Show: ({ data, onNavigate }) => {
    const who = useWho(data);
    return (
      <Rows>
        {data.map((it) => <Row key={`${it.kind}:${it.id}`} icon={LIBRARY_ICONS[it.kind]} name={it.name} line={sayStarred(it, who)} to={libraryItemPath(it)} onNavigate={onNavigate} />)}
      </Rows>
    );
  },
};
