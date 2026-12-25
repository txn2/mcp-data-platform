import { NumberField, SizeField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import type { SectionPlan } from "../section/meet";
import { Section } from "../section/Section";
import { useSection } from "../section/useSection";

const NAMES = ["max_upload_bytes", "extract_max_members", "extract_max_member_bytes", "extract_max_total_bytes", "zip_max_bytes"] as const;
type Name = (typeof NAMES)[number];

/** `limits` says what counts now; a number that is not set here is 0 beside it. */
interface Settings extends Partial<Record<Name, number>> {
  limits?: Partial<Record<Name, { value: number; unset_value: number }>>;
}

interface Form extends Record<Name, number | null> {
  /** What counts for each while nothing is saved here. */
  unset: Partial<Record<Name, number>>;
}

const MB = 1024 ** 2;
const GB = 1024 ** 3;
const TB = 1024 ** 4;
const SIZES = ["MB", "GB", "TB"] as ("MB" | "GB" | "TB")[];

const saySize = (n: number | null) => (n === null ? "empty" : formatBytes(n));

const each = <V,>(value: (name: Name) => V) => Object.fromEntries(NAMES.map((n) => [n, value(n)])) as Record<Name, V>;

const PLAN: SectionPlan<Settings, Form, object> = {
  id: "resources",
  path: "/settings/resources",
  fields: [
    { id: "max_upload_bytes", label: "Largest file", say: saySize },
    { id: "extract_max_members", label: "Most files in it", say: (n: number | null) => (n === null ? "empty" : sayCount(n)) },
    { id: "extract_max_member_bytes", label: "Largest file in it", say: saySize },
    { id: "extract_max_total_bytes", label: "All files together", say: saySize },
    { id: "zip_max_bytes", label: "Largest folder download", say: saySize },
  ],
  read: (s) => ({ ...each((n) => s[n] || s.limits?.[n]?.value || null), unset: each((n) => s.limits?.[n]?.unset_value) }),
  // 0 takes the value away, so that a later change of the configuration file counts again.
  write: (f) => each((n) => (f[n] === f.unset[n] ? 0 : (f[n] ?? 0))),
};

const LINE = 100_000_000;

/** How long a download takes over an ordinary line. */
export function sayDownload(bytes: number): string {
  const seconds = (bytes * 8) / LINE;
  if (seconds < 90) return plural(Math.max(1, Math.round(seconds)), "second");
  if (seconds < 5400) return plural(Math.round(seconds / 60), "minute");
  return plural(Math.round(seconds / 3600), "hour");
}

export function Resources() {
  const s = useSection(PLAN);
  return (
    <Section of={s} title="Resources" about="How large files can be when people upload, unpack and download them." works="Changes count for the next file. An upload link that somebody has keeps its old limit">
      {(form) => (
        <>
          <SettingsGroup title="Uploading">
            <Setting {...s.setting("max_upload_bytes")} wide>
              <SizeField {...s.on("max_upload_bytes")} required min={MB} max={50 * GB} units={SIZES} help="For uploads in the portal, upload links, forms, exports and attachments of a mailbox. If something in front of the portal, such as a proxy, has a limit too, the smaller one counts." />
            </Setting>
          </SettingsGroup>
          <SettingsGroup title="Unpacking an archive or a folder of a bucket" about="If one of these is passed, nothing is unpacked, and the person is told why.">
            <Setting {...s.setting("extract_max_members")}>
              <NumberField {...s.on("extract_max_members")} required min={1} max={500_000} example="100,000" />
            </Setting>
            <Setting {...s.setting("extract_max_member_bytes")}>
              <SizeField {...s.on("extract_max_member_bytes")} required min={MB} max={50 * GB} units={SIZES} help="After it is unpacked." />
            </Setting>
            <Setting {...s.setting("extract_max_total_bytes")}>
              <SizeField
                {...s.on("extract_max_total_bytes")}
                required
                min={MB}
                max={TB}
                units={SIZES}
                also={(n) => (n < (form.extract_max_member_bytes ?? 0) ? "All files together have to be at least as large as the largest file." : "")}
                help="After they are unpacked."
              />
            </Setting>
          </SettingsGroup>
          <SettingsGroup title="Downloading">
            <Setting {...s.setting("zip_max_bytes")} wide>
              <SizeField {...s.on("zip_max_bytes")} required min={MB} max={TB} units={SIZES} help="The size of all files in it, before they are packed. When it is larger, people are asked to choose fewer files." />
              {form.zip_max_bytes !== null && <p className="text-xs text-muted-foreground">With 100 Mbit in a second, a download of this size takes about {sayDownload(form.zip_max_bytes)}.</p>}
            </Setting>
            <div className="col-span-full grid gap-0.5">
              <span className="font-semibold">Most files in one download</span>
              <span>1,000 chosen files, or 100,000 in folders</span>
              <span className="text-xs text-muted-foreground">This cannot be changed.</span>
            </div>
          </SettingsGroup>
        </>
      )}
    </Section>
  );
}
