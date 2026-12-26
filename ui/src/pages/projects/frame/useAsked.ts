import type { Navigate } from "../words";

const NEW = "new";

/** The address of a part with one of its forms open, such as "/projects/p1/work?new=item". */
export const withNew = (path: string, what: string, more: Record<string, string> = {}) => `${path}?${new URLSearchParams({ [NEW]: what, ...more })}`;

/**
 * Which form the address asks for, and how to open and close one. The Add menu
 * of a project leads to the part that has the form, and Back closes it.
 */
export function useAsked(location: string, onNavigate: Navigate) {
  const [path = "", search = ""] = location.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  const at = (what: string | null) => {
    const next = new URLSearchParams(search);
    if (what) next.set(NEW, what);
    else next.delete(NEW);
    const said = next.toString();
    return said ? `${path}?${said}` : path;
  };
  return {
    asked: q.get(NEW),
    open: (what: string) => onNavigate(at(what), { replace: true }),
    close: () => onNavigate(at(null), { replace: true }),
  };
}
