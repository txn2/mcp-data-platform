/** inApp is an item's portal address as the shell navigates to it. */
export function inApp(path: string | undefined): string {
  if (!path) return "";
  return path.startsWith("/portal/") ? path.slice("/portal".length) : path;
}
