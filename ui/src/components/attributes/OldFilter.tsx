import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plainName } from "./attributeList";

/**
 * An older link can narrow by whether an attribute has a value, which no list does now. `redirectFor` keeps the
 * attribute in `?old=`, so that the list does not look as if it were narrowed.
 */
export function OldFilter({ currentPath, nameOf, nouns, onNavigate }: { currentPath: string; nameOf: (attribute: string) => string | undefined; /** "projects" */ nouns: string; onNavigate: (path: string, options?: { replace?: boolean }) => void }) {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const query = new URLSearchParams(search);
  const old = query.getAll("old");
  if (old.length === 0) return null;
  query.delete("old");
  return (
    <Note title={`The link also had a filter by ${old.map((id) => `“${nameOf(id) ?? plainName(id)}”`).join(" and ")} that does not exist any more.`}>
      <p>The list can show more {nouns} than the link was made for.</p>
      <Button type="button" variant="link" className="px-0" onClick={() => onNavigate(`${route}${query.size ? `?${query}` : ""}`, { replace: true })}>Close this note</Button>
    </Note>
  );
}
