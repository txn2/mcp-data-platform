import type { Navigate } from "../words";

/** What a page keeps in its address beside the state of its list. */
export function useParams(currentPath: string, onNavigate: Navigate) {
  const [path = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  return {
    get: (name: string) => q.get(name),
    set: (change: Record<string, string | null>) => {
      Object.entries(change).forEach(([k, v]) => (v ? q.set(k, v) : q.delete(k)));
      const text = q.toString();
      onNavigate(text ? `${path}?${text}` : path, { replace: true });
    },
  };
}
