import { useIsFavorite, useSetFavorite, type LibraryKind } from "@/api/portal/hooks/library";
import { StarButton } from "@/pages/assets/parts/StarButton";

/** The star beside the name of one thing that does not say itself whether it is starred (#3654). An application and a site are given by name. */
export function StarOf({ kind, id }: { kind: Exclude<LibraryKind, "file">; id: string }) {
  const starred = useIsFavorite(kind, id);
  const { mutate } = useSetFavorite();
  return <StarButton starred={starred} onStar={(on, then) => mutate({ kind, id, on }, then)} />;
}
