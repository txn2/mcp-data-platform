/** threadInHash is the thread the address names with #thread-<id>, or null:
 *  how a notification's link opens one thread, in the Inbox (#2603) and on
 *  the item a thread is about (#2906). */
export function threadInHash(): string | null {
  const m = /^#thread-([A-Za-z0-9_-]+)$/.exec(window.location.hash);
  return m?.[1] ?? null;
}
