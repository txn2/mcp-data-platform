import type { Navigate } from "../words";

/** Choices that stand in the address of a tab. Changing one adds no step to go back through. */
export function useQueryPart(currentPath: string, go: Navigate): [URLSearchParams, (next: Record<string, string>) => void] {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const query = new URLSearchParams(search);
  return [query, (next) => {
    for (const [name, value] of Object.entries(next)) {
      if (value) query.set(name, value);
      else query.delete(name);
    }
    go(`${route}${query.size ? `?${query}` : ""}`, { replace: true });
  }];
}
