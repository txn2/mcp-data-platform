/** The moment access or a link ends, short enough for a line: "Dec 29, 4:10 PM", with the year when it is another. */
export function sayDay(at: Date | string, now: Date = new Date()): string {
  const d = new Date(at);
  return d.toLocaleString("en-US", { month: "short", day: "numeric", ...(d.getFullYear() !== now.getFullYear() && { year: "numeric" }), hour: "numeric", minute: "2-digit" });
}
