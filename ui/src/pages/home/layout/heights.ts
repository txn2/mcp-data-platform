const keyOf = (id: string) => `portal-home-height:${id}`;

/**
 * How high a widget was when it was last here, so that it has that height while
 * it loads and the widgets below stay where they are. 0 for one that was not
 * shown, since it was empty; undefined for one that never was here.
 */
export function heightKept(id: string): number | undefined {
  try {
    const kept = localStorage.getItem(keyOf(id));
    return kept === null ? undefined : Number(kept) || 0;
  } catch {
    return undefined;
  }
}

export function keepHeight(id: string, height: number) {
  try {
    localStorage.setItem(keyOf(id), String(height));
  } catch {
    // Storage is blocked: the widget has its usual height while it loads.
  }
}
