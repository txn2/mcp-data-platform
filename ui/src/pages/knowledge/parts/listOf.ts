import { fromAddress, toAddress } from "@/lib/list";

/** The list at path, as it was when the thing at currentPath was opened from it. */
export const listOf = (path: string, currentPath: string): string => path + toAddress(fromAddress(/\?[^#]*/.exec(currentPath)?.[0] ?? ""));
