/** Clears every text that was kept in this browser and not saved, for signing out. */
export function forgetDrafts(): void {
  try {
    const keys = Array.from({ length: localStorage.length }, (_, i) => localStorage.key(i) ?? "");
    for (const key of keys) if (key.startsWith("portal-draft:")) localStorage.removeItem(key);
  } catch {
    // Storage is blocked, so nothing was kept.
  }
}
