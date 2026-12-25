/** inApp is an item's portal address as the shell navigates to it. */
export function inApp(path: string | undefined): string {
  if (!path) return "";
  return path.startsWith("/portal/") ? path.slice("/portal".length) : path;
}

/** inBase is the other way: the address the browser needs for a path of the shell. */
export const inBase = (path: string): string => import.meta.env.BASE_URL.replace(/\/+$/, "") + path;
