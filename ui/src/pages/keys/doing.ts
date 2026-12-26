import type { ApiKey } from "@/api/admin/hooks/apiKeys";

/** What is being done to a key, in a window over the list. */
export type KeyDoing =
  | { what: "make"; /** The person it is for, where that is known. */ owner?: string }
  | { what: "change" | "replace" | "confirm"; k: ApiKey }
  | { what: "delete"; keys: ApiKey[] }
  | { what: "made"; k: ApiKey; value: string; again: boolean };

const SET_IN_FILE = "It is set in the configuration file";
export const IN_FILE = "They are set through the API or in the configuration file.";

export const whyNotChange = (k: ApiKey) => (k.set_in === "file" ? SET_IN_FILE : undefined);
export const whyNotReplace = (k: ApiKey) => whyNotChange(k) ?? (k.state === "ended" ? "It has ended. Make a new one" : k.attention === "unconfirmed" ? "It has to be confirmed first" : undefined);
export const whyNotDelete = (k: ApiKey) => (k.set_in === "file" ? "Remove it from the configuration file" : undefined);
