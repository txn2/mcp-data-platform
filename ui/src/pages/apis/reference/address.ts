export const REFERENCE = "/admin/api-reference";

/** The page of one operation of the portal, by the name the server gives it. */
export const operationPath = (name: string, query = "") => `${REFERENCE}/${encodeURIComponent(name)}${query && `?${query}`}`;
