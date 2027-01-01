import { useAuthStore } from "@/stores/auth";

// Text that somebody typed and has not saved, kept in this browser so that a
// closed tab does not lose it. It is kept under who they are, so that the next
// person to sign in here is not shown it, and signing out clears it.

const PREFIX = "portal-draft:";
const DAYS = 30;

export interface Draft<V> {
  value: V;
  /** When it was typed last. */
  at: string;
}

const whoNow = () => {
  const user = useAuthStore.getState().user;
  return user?.email ?? user?.user_id ?? "";
};
const placeOf = (key: string) => `${PREFIX}${whoNow()}:${key}`;

export function readDraft<V>(key: string): Draft<V> | null {
  try {
    const kept = JSON.parse(localStorage.getItem(placeOf(key)) ?? "null") as Draft<V> | null;
    const old = Date.now() - DAYS * 86_400_000;
    return kept && Date.parse(kept.at) > old ? kept : null;
  } catch {
    return null;
  }
}

export function keepDraft<V>(key: string, value: V): void {
  if (!whoNow()) return;
  try {
    localStorage.setItem(placeOf(key), JSON.stringify({ value, at: new Date().toISOString() } satisfies Draft<V>));
  } catch {
    // Storage is blocked or full: the text is only on the page.
  }
}

export function dropDraft(key: string): void {
  try {
    localStorage.removeItem(placeOf(key));
  } catch {
    // Storage is blocked, so nothing was kept.
  }
}

/** Tells when another tab kept or dropped the text, or signed out. */
export function onDraftElsewhere(key: string, changed: () => void): () => void {
  const heard = (e: StorageEvent) => {
    if (e.key === null || e.key === placeOf(key)) changed();
  };
  window.addEventListener("storage", heard);
  return () => window.removeEventListener("storage", heard);
}
