// Old addresses of Personas and Secrets, which kept what was open or chosen in
// other words.

const RENAMED: Record<string, Record<string, string>> = {
  "/admin/secrets": { value: "f.state", project: "f.project" },
  // The page of a tool leads to the personas that can use it.
  "/admin/personas": { affects: "f.tool" },
};

/** peopleRedirect is the address that an old one of these pages has now. */
export function peopleRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  const { pathname, searchParams: q, hash } = url;
  const persona = q.get("persona");
  if (pathname === "/admin/personas" && persona) return `${pathname}/${encodeURIComponent(persona)}`;
  const old = Object.entries(RENAMED[pathname] ?? {}).filter(([was]) => q.get(was));
  if (old.length === 0) return null;
  for (const [was, is] of old) {
    q.append(is, q.get(was)!);
    q.delete(was);
  }
  q.delete("sub");
  return `${pathname}?${q}${hash}`;
}
