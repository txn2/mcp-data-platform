const PAGES: Record<string, string> = {
  asset: "/assets", collection: "/collections", view: "/views", project: "/projects", page: "/knowledge/pages", file: "/resources",
  prompt: "/prompts", automation: "/automations", application: "/applications", site: "/sites",
};

/** The portal path that opens what a person opened or starred (#2505, #3654). */
export const libraryItemPath = ({ kind, id }: { kind: string; id: string }): string => `${PAGES[kind] ?? "/assets"}/${encodeURIComponent(id)}`;

/** Opens the Favorites panel of the bar, over Home. */
export const FAVORITES_PANEL = "/#favorites";
