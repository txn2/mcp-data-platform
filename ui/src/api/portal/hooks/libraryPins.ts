// What each library a script loads says beside its newest version (#3252),
// as GET /portal/scripts/{id} answers it under libraries. Written by hand
// beside the generated types until they are regenerated.

/** PinChange is one version of a library the script has not taken. */
export interface PinChange {
  version: number;
  summary: string;
  author: string;
  created_at: string;
}

/** LibraryPin is one library the script loads. */
export interface LibraryPin {
  /** The library as the load names it; a vendor library's is "<catalog>/<name>". */
  name: string;
  /** The version the script loads. */
  version: number;
  /** The newest saved version; 0 when the server does not know it (a vendor library). */
  latest: number;
  behind: boolean;
  /** The versions after the pinned one up to the newest, oldest first. */
  changes: PinChange[];
  vendor?: boolean;
}
