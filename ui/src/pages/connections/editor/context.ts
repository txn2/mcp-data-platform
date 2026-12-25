import * as React from "react";

import type { CheckAnswer, Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind, OneConnection } from "@/api/admin/hooks/connectionList";
import type { Way } from "./auth/ways";

/** What every part of the editor works with. */
export interface Editor {
  kind: ConnectionKind;
  name: string;
  /** Missing while a connection is added. */
  connection?: OneConnection;
  /** The settings as they are saved, or as a new connection starts. */
  start: Config;
  config: Config;
  /** Changes some settings. An empty value takes one out. */
  set: (part: Config) => void;
  /** Puts other settings in the place of all of them. */
  replace: (config: Config) => void;
  /** The address changed, so a stored secret has to be entered again. */
  moved: boolean;
  /** Why the secret at this place in the settings has to be entered now, or "". */
  again: (path: string) => string;
  /** How it signs in to a system that is called over the web. */
  way: Way | null;
  setWay: (way: Way) => void;
  /** What the last check found at this address with this user: catalogs, schemas, buckets. */
  names?: CheckAnswer["names"];
  /** Tries the settings, some of them changed first, without saving them. */
  check: (part?: Config) => void;
  servers: number;
  redirectUrl: string;
}

export const EditorContext = React.createContext<Editor | null>(null);

export function useEditor(): Editor {
  const editor = React.useContext(EditorContext);
  if (!editor) throw new Error("useEditor is used outside a connection editor");
  return editor;
}
