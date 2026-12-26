import * as React from "react";

import { useCheckSettings, type CheckAnswer, type Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { asText, without, withValues } from "./config";

/** Settings that do not change which names the other system lists. */
const NOT_THE_PLACE = ["catalog", "schema", "bucket_prefix", "read_only", "default_limit", "max_limit", "timeout", "max_get_size", "max_put_size", "standalone"];
const placeOf = (config: Config) => asText(without(config, NOT_THE_PLACE));

/** Trying the settings before they are saved. An answer holds only for the settings it was given for. */
export function useCheck({ kind, name, config, onAsk }: {
  kind: ConnectionKind;
  name: string;
  config: Config;
  /** The stored secrets that the server asks for again with these settings. */
  onAsk: (paths: string[], sent: Config) => void;
}) {
  const { mutate, data, error, isPending } = useCheckSettings();
  const [sent, setSent] = React.useState<Config | null>(null);
  const [names, setNames] = React.useState<{ found: NonNullable<CheckAnswer["names"]>; place: string } | null>(null);
  const run = React.useCallback((part: Config = {}) => {
    const now = withValues(config, part);
    setSent(now);
    mutate({ kind, name, config: now }, {
      onSuccess: (answer) => {
        if (answer.names) setNames({ found: answer.names, place: placeOf(now) });
        if (answer.state === "enter_again") onAsk(answer.fields ?? [], now);
      },
    });
  }, [kind, name, config, mutate, onAsk]);
  const current = sent !== null && asText(sent) === asText(config);
  const done = current && !isPending;
  return {
    run,
    running: isPending && current,
    /** There is an answer, or a reason why there is none. */
    done,
    answer: done ? data : undefined,
    error: done ? error : null,
    names: names?.place === placeOf(config) ? names.found : undefined,
  };
}

export type Check = ReturnType<typeof useCheck>;
