import { ConfigField, ConfigGroup, update, type ConfigFormProps } from "./fields";

// How large a stored file a call on an api connection may send (#3201), beside
// how long the call may take to send it.

const LEAST_MB = 1;
const MOST_MB = 2048;

/** fileSizeError is what is wrong with the largest file as typed, or null. Empty is the default. */
export function fileSizeError(config: Record<string, unknown>): string | null {
  const v = config.max_file_mb;
  if (v === undefined || v === null || v === "") return null;
  const mb = Number(v);
  if (Number.isInteger(mb) && mb >= LEAST_MB && mb <= MOST_MB) return null;
  return `Enter a size from ${LEAST_MB} to ${MOST_MB}.`;
}

const UNIT_SECONDS: Record<string, number> = { ms: 0.001, s: 1, m: 60, h: 3600 };

/**
 * secondsOf is a timeout in seconds as the field shows it. One set in the
 * configuration file is a duration (90s, 1m30s); one saved here is a number.
 */
export function secondsOf(timeout: unknown): string {
  const text = String(timeout ?? "").trim();
  const parts = [...text.matchAll(/(\d+(?:\.\d+)?)(ms|s|m|h)/g)];
  if (parts.length === 0) return text;
  return String(parts.reduce((sum, [, n, unit]) => sum + Number(n) * UNIT_SECONDS[unit!]!, 0));
}

const numberOf = (v: string) => (v ? Number(v) : undefined);

export function FilesSentFields({ config, onChange }: ConfigFormProps) {
  const error = fileSizeError(config);
  return (
    <ConfigGroup title="Files sent">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <ConfigField
          label="Largest file (MB)"
          help={
            error
              ? undefined
              : `From ${LEAST_MB} to ${MOST_MB}. A call that sends a larger stored file is refused before anything is sent.`
          }
          error={error}
          type="number"
          value={String(config.max_file_mb ?? "")}
          onChange={(v) => onChange(update(config, "max_file_mb", numberOf(v)))}
          placeholder="100"
        />
        <ConfigField
          label="Request timeout (seconds)"
          type="number"
          value={secondsOf(config.call_timeout)}
          onChange={(v) => onChange(update(config, "call_timeout", numberOf(v)))}
          placeholder="60"
        />
      </div>
    </ConfigGroup>
  );
}
