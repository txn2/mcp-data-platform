import { toAddress, type ListState } from "@/lib/list";

export const MEMORY_PATH = "/knowledge/memory";

/** One memory, with the list it was opened from, so that the way back leads there. */
export const memoryPath = (id: string, state?: ListState) => `${MEMORY_PATH}/${encodeURIComponent(id)}${state ? toAddress(state) : ""}`;
