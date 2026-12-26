/**
 * What a person reads for a tool: its title, else its name in words, as the
 * server writes it. An address such as endpoint:orders stays what it is.
 */
export function formatToolName(name: string, title?: string): string {
  if (title) return title;
  if (name.includes(":")) return name;
  return name.split("_").filter(Boolean).map((w) => w[0]!.toUpperCase() + w.slice(1)).join(" ") || name;
}
