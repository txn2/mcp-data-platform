const told = new Set<() => void>();

/** Calls `forget` when the texts are cleared, for a part that has them in its memory too and would keep them again. */
export function onForget(forget: () => void): () => void {
  told.add(forget);
  return () => void told.delete(forget);
}

/** Clears every text that was kept in this browser and not saved, for signing out. */
export function forgetDrafts(): void {
  told.forEach((forget) => forget());
  try {
    const keys = Array.from({ length: localStorage.length }, (_, i) => localStorage.key(i) ?? "");
    for (const key of keys) if (key.startsWith("portal-draft:")) localStorage.removeItem(key);
  } catch {
    // Storage is blocked, so nothing was kept.
  }
}
