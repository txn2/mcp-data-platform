/** One operation with the start that is added to its path: "GET /v2/orders". */
export const withStart = (start: string, example?: { method: string; path: string }) => `${example?.method ?? "GET"} ${start.trim().replace(/\/$/, "")}${example?.path ?? "/orders"}`;
