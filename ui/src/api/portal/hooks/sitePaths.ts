import { useMutation } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { resourceFetchRaw } from "../../resources/client";

// Check addresses (#3150): what each of a list of paths gets from an
// environment, decided by the routing it serves, with no page fetched.

/** The most paths one check takes. */
export const MAX_CHECKED_PATHS = 5000;

/** What a request for one path gets. */
export interface PathAnswer {
  path: string;
  /** page, file, redirect, not_found, endpoint, offline, unreadable or invalid. */
  result: string;
  status?: number;
  target?: string;
  content_type?: string;
  from?: string;
}

export interface PathCheck {
  environment: string;
  release: number;
  checked: number;
  counts: Record<string, number>;
  /** Every path whose answer is anything but a page, in the order given. */
  not_pages: PathAnswer[];
  note?: string;
}

/** The paths a list holds, as the server reads it: trimmed, blank lines and # lines skipped. */
export function pathLines(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => l !== "" && !l.startsWith("#"));
}

export function useCheckPaths(site: string, environment: string) {
  return useMutation({
    mutationFn: (paths: string[]) =>
      apiFetch<PathCheck>(
        `/sites/${encodeURIComponent(site)}/environments/${encodeURIComponent(environment)}/check-paths`,
        {
          method: "POST",
          body: JSON.stringify({ paths }),
        },
      ),
  });
}

/** Reads a text resource's content as the signed-in person. */
export async function readResourceText(id: string): Promise<string> {
  const res = await resourceFetchRaw(`/${encodeURIComponent(id)}/content`);
  if (!res.ok)
    throw new Error(`The resource could not be read (${res.status}).`);
  return res.text();
}
