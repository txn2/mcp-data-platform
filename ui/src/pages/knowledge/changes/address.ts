import { toAddress, type ListState } from "@/lib/list";

export const CHANGES_PATH = "/knowledge/changes";

/** One change, with the list it was opened from, so that the way back leads there. */
export const changePath = (id: string, state?: ListState) => `${CHANGES_PATH}/${encodeURIComponent(id)}${state ? toAddress(state) : ""}`;
