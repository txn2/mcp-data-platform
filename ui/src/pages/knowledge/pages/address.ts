// The addresses of the knowledge pages.

export const PAGES_PATH = "/knowledge/pages";
export const TRASH_PATH = "/knowledge/trash";
export const NEW_PAGE = "/knowledge/new";

/** A new page that begins with this title. */
export const newPagePath = (title = "") => (title ? `${NEW_PAGE}?title=${encodeURIComponent(title)}` : NEW_PAGE);

export const pagePath = (id: string, search = "") => `${PAGES_PATH}/${encodeURIComponent(id)}${search}`;
export const editPagePath = (id: string) => `${PAGES_PATH}/${encodeURIComponent(id)}/edit`;
