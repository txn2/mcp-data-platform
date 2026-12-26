// The addresses of a tool's page (#3442): the tool, and each of its tabs.

export type ToolTab = "overview" | "try" | "activity" | "enrichment" | "visibility";

export const toolPath = (name: string, tab: ToolTab = "overview", query: Record<string, string> = {}): string => {
  const q = new URLSearchParams(query).toString();
  return `/admin/tools/${encodeURIComponent(name)}${tab === "overview" ? "" : `/${tab}`}${q ? `?${q}` : ""}`;
};

/** Try it, with what a recorded call sent. */
export const runAgainPath = (name: string, event: string): string => toolPath(name, "try", { from: event });
