import * as React from "react";

import type { Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { canonicalizeOAuthConfig } from "@/pages/settings/connections/oauthVocabulary";
import { settingName } from "../settingNames";
import { changeWay, wayOf, type Way } from "./auth/ways";
import { asText, withValues, without } from "./config";
import { elsewhere } from "./elsewhere";

export interface Words {
  name: string;
  description: string;
}

const OLD_NAMES: Record<string, string> = { grant: "oauth_grant", authorization_url: "oauth_authorization_url", token_url: "oauth_token_url", client_id: "oauth_client_id", client_secret: "oauth_client_secret", scope: "oauth_scope", prompt: "oauth_prompt" };

/** Saved settings under the names the editor uses: old names of OAuth settings are read as the new ones. */
export function tidied(kind: ConnectionKind, saved: Config): Config {
  const old = saved.oauth;
  const nested = kind === "mcp" && old && typeof old === "object" ? Object.fromEntries(Object.entries(old).map(([k, v]) => [OLD_NAMES[k] ?? `oauth_${k}`, v])) : {};
  const flat = kind === "mcp" ? { ...nested, ...without(saved, ["oauth"]) } : saved;
  return withValues(canonicalizeOAuthConfig(flat), {});
}

export const isWeb = (kind: ConnectionKind): boolean => kind === "api" || kind === "graphql" || kind === "mcp";

/** The names of the settings that differ, each once. */
export function changedNames(kind: ConnectionKind, was: Config, now: Config): string[] {
  const keys = [...new Set([...Object.keys(now), ...Object.keys(was)])].filter((k) => asText(was[k]) !== asText(now[k]));
  return [...new Set(keys.map((k) => settingName(kind, k)))];
}

/** What is typed into the editor, and how it differs from what is saved. */
export function useDraft({ kind, saved, isNew, words, onWords }: { kind: ConnectionKind; saved: Config; isNew: boolean; words: Words; onWords: (words: Words) => void }) {
  const [start, setStart] = React.useState(() => ({ config: tidied(kind, saved), description: words.description }));
  const [config, setConfig] = React.useState(start.config);
  const firstWay = () => (isWeb(kind) && !isNew ? wayOf(start.config) : null);
  const [way, setWay] = React.useState<Way | null>(firstWay);
  // Another settings page is drawn after "Take theirs", so that the fields that hold text of their own start again.
  const [round, setRound] = React.useState(0);

  const set = React.useCallback((part: Config) => setConfig((now) => withValues(now, part)), []);
  const choose = (next: Way) => {
    setConfig((now) => {
      const changed = changeWay(now, way, next, kind);
      // Going back to the saved way brings its settings back.
      return !isNew && next === wayOf(start.config) ? { ...start.config, ...without(changed, Object.keys(start.config).filter((k) => !(k in now))) } : changed;
    });
    setWay(next);
  };
  const take = (theirs: { config: Config; description: string }) => {
    const next = tidied(kind, theirs.config);
    setStart({ config: next, description: theirs.description });
    setConfig(next);
    setWay(isWeb(kind) ? wayOf(next) : null);
    onWords({ ...words, description: theirs.description });
    setRound((n) => n + 1);
  };
  const changed = changedNames(kind, start.config, config);
  const movedBy = isNew ? "" : elsewhere(start.config, config);
  return {
    start: start.config,
    config,
    set,
    replace: setConfig,
    way,
    setWay: choose,
    take,
    round,
    /** Why the stored secrets would go somewhere else than they were saved for. */
    movedBy,
    moved: movedBy !== "",
    /** The settings that were typed. */
    changed,
    changes: words.description === start.description ? changed : ["Description", ...changed],
  };
}

export type Draft = ReturnType<typeof useDraft>;
