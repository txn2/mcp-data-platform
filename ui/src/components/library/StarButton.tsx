import { useState } from "react";
import { Star } from "lucide-react";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { useIsFavorite, useSetFavorite, type LibraryKind } from "@/api/portal/hooks/library";
import { cn } from "@/lib/utils";

/** Whether an item is one of the reader's favorites, and what changes it. */
function useStar(kind: LibraryKind, id: string, given?: boolean) {
  const listed = useIsFavorite(kind, id, given === undefined);
  const known = given ?? listed;
  // A click holds its result until what the listing reports changes.
  const [clicked, setClicked] = useState<{ from: boolean; on: boolean } | null>(null);
  const starred = clicked && clicked.from === known ? clicked.on : known;
  const setFavorite = useSetFavorite();
  return {
    starred,
    busy: setFavorite.isPending,
    label: starred ? "Remove from favorites" : "Add to favorites",
    icon: <Star aria-hidden className={cn("size-4", starred && "fill-warn text-warn")} />,
    change: () => {
      setClicked({ from: known, on: !starred });
      setFavorite.mutate({ kind, id, on: !starred }, { onError: () => setClicked(null) });
    },
  };
}

/** StarItem is the star as an item of a menu. */
export function StarItem({ kind, id }: { kind: LibraryKind; id: string }) {
  const { icon, label, busy, change } = useStar(kind, id);
  return <DropdownMenuItem onSelect={change} disabled={busy}>{icon}{label}</DropdownMenuItem>;
}

/**
 * StarButton adds an asset or collection to the reader's favorites (#2504),
 * the same control everywhere one is shown. Starring is private and grants
 * nothing. "icon" is the round button over a card's tile; "button" is the
 * labelled one in a viewer's action row and a collection's header.
 *
 * A listing that knows each row's star from its own page passes starred
 * (#3073); otherwise it is read from the reader's favorites. A click shows its
 * result at once, until the listing reports it.
 */
export function StarButton({
  kind,
  id,
  variant = "button",
  className,
  starred: given,
}: {
  kind: LibraryKind;
  id: string;
  variant?: "icon" | "button";
  className?: string;
  starred?: boolean;
}) {
  const { starred, label, icon, busy, change } = useStar(kind, id, given);
  const word = starred ? "Starred" : "Star";
  const toggle = (e: React.MouseEvent) => {
    // A star on a card sits inside the card's own link.
    e.preventDefault();
    e.stopPropagation();
    change();
  };
  if (variant === "icon") {
    return (
      <button
        type="button"
        aria-label={label}
        aria-pressed={starred}
        title={label}
        disabled={busy}
        onClick={toggle}
        className={cn(
          "flex size-9 items-center justify-center rounded-full border bg-background/90 shadow-sm transition-colors hover:bg-accent",
          className,
        )}
      >
        {icon}
      </button>
    );
  }
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      aria-pressed={starred}
      aria-label={`${word}. ${label}`}
      disabled={busy}
      onClick={toggle}
      className={className}
    >
      {icon}
      {word}
    </Button>
  );
}
