import { useBuckets, type MapPreset, type MapRegion } from "@/api/admin/hooks/mapRegions";
import { SwitchField, ListField, RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { TextField } from "@/components/ui/text-field";
import type { Risk } from "@/lib/settings";
import { plural } from "@/lib/values";
import { connectionsOf, knownConnection } from "../section/connections";
import type { SectionPlan } from "../section/meet";
import { Section } from "../section/Section";
import { Texts } from "../section/Texts";
import { useSection, type SectionOf } from "../section/useSection";
import { sayDetail } from "./area";
import { DetailPicture } from "./DetailPicture";
import { bareHost, siteProblem } from "./hosts";
import { Regions } from "./Regions";

interface Values {
  enabled?: boolean;
  s3_connection?: string;
  bucket?: string;
  max_zoom?: number;
  source_url?: string;
  allowed_origins?: string[] | null;
  resolved_bucket?: string;
}

/** The values stand under `settings`, beside the regions. Without a database they stand alone. */
interface Settings extends Values {
  settings?: Values;
  regions?: MapRegion[];
  presets?: MapPreset[];
}

interface Form {
  enabled: boolean;
  max_zoom: string;
  allowed_origins: string[];
  /** The storage of the portal itself, or another connection. */
  kept: "own" | "other";
  s3_connection: string | null;
  bucket: string;
  source: "newest" | "own";
  source_url: string;
}

const FETCHING_MS = 2000;
const FOLDER = "maps/uploads/";
const STORAGE = connectionsOf("s3", "storage");
const ZOOMS = Array.from({ length: 15 }, (_, i) => ({ value: String(i + 1), label: `${i + 1}, ${sayDetail(i + 1)}` }));

const withScheme = (host: string) => (host.startsWith("http://") ? host : `https://${host}`);
const placeOf = (f: Form) => [f.kept, f.kept === "other" ? f.s3_connection : "", f.bucket.trim()].join(" ");

const PLAN: SectionPlan<Settings, Form, object> = {
  id: "maps",
  path: "/settings/maps",
  fields: [
    { id: "enabled", label: "Show streets on maps", noUsual: true },
    { id: "max_zoom", label: "Level of detail", say: (z: string) => `${z}, ${sayDetail(Number(z))}` },
    { id: "allowed_origins", label: "Allowed websites", say: (all: string[]) => all.join(", ") || "none" },
    { id: "kept", label: "Store map files in", from: "s3_connection", noUsual: true, say: (k: Form["kept"]) => (k === "own" ? "this portal’s storage" : "another storage connection") },
    { id: "s3_connection", label: "Storage connection", noUsual: true },
    { id: "bucket", label: "Bucket", noUsual: true, say: (b: string) => b || "the default bucket" },
    { id: "source", label: "Map source", from: "source_url", noUsual: true, say: (k: Form["source"]) => (k === "own" ? "your own file" : "the latest public map") },
    { id: "source_url", label: "File URL", noUsual: true },
  ],
  read: ({ settings, ...flat }) => {
    const v = { ...settings, ...flat };
    return {
      enabled: v.enabled ?? false,
      max_zoom: String(v.max_zoom ?? 14),
      allowed_origins: (v.allowed_origins ?? []).map(bareHost),
      kept: v.s3_connection ? "other" : "own",
      s3_connection: v.s3_connection || null,
      bucket: v.bucket ?? "",
      source: v.source_url ? "own" : "newest",
      source_url: v.source_url ?? "",
    };
  },
  write: (f) => ({
    enabled: f.enabled,
    max_zoom: Number(f.max_zoom),
    allowed_origins: f.allowed_origins.map(withScheme),
    s3_connection: f.kept === "other" ? (f.s3_connection ?? "") : "",
    bucket: f.bucket.trim(),
    source_url: f.source === "own" ? f.source_url.trim() : "",
  }),
  again: (view) => (view?.settings.regions?.some((r) => r.state === "queued" || r.state === "fetching") ? FETCHING_MS : false),
};

function risksOf(was: Form | undefined, now: Form | undefined, regions: MapRegion[]): Risk[] {
  const risks: Risk[] = [];
  if (!was || !now) return risks;
  if (was.enabled && !now.enabled) risks.push({ title: "Turn off streets on maps?", text: `Maps in assets show no streets until you turn this on again.${regions.length ? ` ${regions.length === 1 ? "The region is kept" : `The ${plural(regions.length, "region")} are kept`}.` : ""}`, act: "Turn off" });
  if (regions.length > 0 && placeOf(was) !== placeOf(now)) risks.push({ title: "Change where map files are stored?", text: "New regions are stored in the new location. Existing regions stay where they are and keep working until you refresh them.", act: "Change" });
  return risks;
}

function sayOff(regions: MapRegion[]): string {
  if (regions.length === 0) return "";
  const fetching = regions.filter((r) => r.state === "fetching").map((r) => `${r.name} is still being downloaded and will finish. `);
  return `${plural(regions.length, "region")} ${regions.length === 1 ? "is" : "are"} kept. ${fetching.join("")}${fetching.length ? "No other regions are downloaded." : "No regions are downloaded."}`;
}

/** Off, and nobody is turning it on. */
const isOff = ({ was, form }: { was?: Form; form?: Form }) => was?.enabled === false && form?.enabled === false;

const sayTrouble = (on: boolean | undefined, trouble: string | undefined) => on && trouble && <><b>{trouble}.</b> See the reason next to {/^(One|1) /.test(trouble) ? "it" : "each region"}.</>;

export function Maps() {
  const s = useSection(PLAN);
  const { was, form: now } = s;
  const { regions = [], presets = [], settings } = s.view?.settings ?? {};
  const still = s.section.still !== undefined;
  return (
    <Section
      of={{ ...s, section: { ...s.section, risks: risksOf(was, now, regions) } }}
      title="Maps"
      about="Street maps shown in assets. Each region is stored in this portal, so maps do not load anything from other websites."
      trouble={sayTrouble(was?.enabled, s.view?.attention)}
      note={!still && isOff(s) && <><b>Streets are turned off.</b> {sayOff(regions)}</>}
    >
      {(form) => (
        <>
          <Regions regions={regions} presets={presets} on={was?.enabled === true} still={still} />
          <SettingsGroup title="Settings for all regions">
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help="When this is off, maps in assets show no streets. Your regions are kept." />
            </Setting>
            <Setting {...s.setting("max_zoom")} wide>
              <ListField {...s.on("max_zoom")} required options={ZOOMS} help="Each level roughly doubles the size of a region. People can zoom in further, but no more detail appears." />
              <DetailPicture zoom={Number(form.max_zoom)} />
              {form.max_zoom !== was?.max_zoom && <p className="text-xs text-muted-foreground">Existing regions keep their level of detail until you refresh them.</p>}
            </Setting>
            <Setting {...s.setting("allowed_origins")} wide>
              <Texts {...s.on("allowed_origins")} one="website" max={50} placeholder="www.example.com" check={siteProblem} fix={bareHost} help="Other websites that can show these maps. Your own sites and this portal are always allowed. Use *.example.com to allow every subdomain (example.com itself is not included)." />
            </Setting>
          </SettingsGroup>
          <Files s={s} form={form} resolved={settings?.resolved_bucket} />
        </>
      )}
    </Section>
  );
}

function fileProblem(text: string): string {
  if (!/^https?:\/\/[^\s/]+\/\S+$/.test(text.trim())) return "Enter a full address, such as https://files.example.com/planet.pmtiles.";
  return /\.pmtiles(\?|$)/.test(text.trim()) ? "" : "The file name must end in .pmtiles.";
}

function Files({ s, form, resolved }: { s: SectionOf<Settings, Form>; form: Form; resolved?: string }) {
  const same = s.was !== undefined && placeOf(s.was) === placeOf(form);
  const bucket = (same && resolved) || form.bucket.trim();
  return (
    <SettingsGroup title="Source and storage">
      <Setting {...s.setting("kept")} wide>
        <RadioField beside {...s.on("kept")} onChange={(kept) => s.set({ kept, bucket: kept === s.was?.kept ? s.was.bucket : "" })} options={[{ value: "own", label: "This portal’s storage" }, { value: "other", label: "Another storage connection" }]} />
      </Setting>
      {form.kept === "other" && (
        <Setting {...s.setting("s3_connection")}>
          <PickOneField {...s.on("s3_connection")} required missing="Choose a connection." source={STORAGE} known={knownConnection(form.s3_connection)} onChange={(s3_connection) => s.set({ s3_connection, bucket: "" })} />
        </Setting>
      )}
      <Setting {...s.setting("bucket")}><Bucket {...s.on("bucket")} connection={form.kept === "other" ? form.s3_connection : null} own={form.kept === "own"} /></Setting>
      <div className="col-span-full grid gap-0.5">
        <span className="font-semibold">Use your own map file</span>
        <span className="wrap-anywhere">
          Upload a .pmtiles file to the folder <code className="font-mono text-code">{FOLDER}</code> in the bucket {bucket && <b>{bucket}</b>}{!bucket && "above"}. It appears as a region with the name of the file. This works without internet access.
        </span>
      </div>
      <Setting {...s.setting("source")} wide>
        <RadioField
          beside
          {...s.on("source")}
          options={[{ value: "newest", label: "Latest public map", help: "OpenStreetMap, updated daily." }, { value: "own", label: "Your own file", help: "For networks without internet access, or for your own map." }]}
          under={{ own: <Setting {...s.setting("source_url")} wide><TextField {...s.on("source_url")} required missing="Enter the address of the file." max={2000} example="https://files.example.com/planet.pmtiles" check={fileProblem} /></Setting> }}
        />
      </Setting>
    </SettingsGroup>
  );
}

/** The buckets of the connection by name. Where it does not list them, the name is typed. */
function Bucket({ connection, own, ...field }: { label: string; value: string; onChange: (value: string) => void; connection: string | null; own: boolean }) {
  const buckets = useBuckets(connection);
  if (own) return <TextField {...field} max={63} help="Leave empty to use this portal’s default bucket." />;
  if (!connection) return <TextField {...field} required reason="Choose a connection first" />;
  if (buckets.isError) return <TextField {...field} required missing="Enter a bucket name." max={63} help="This connection does not list its buckets. Enter the name." />;
  return (
    <PickOneField
      {...field}
      required
      missing="Choose a bucket."
      source={{ word: ["bucket", "buckets"], placeholder: "Search buckets", items: buckets.data?.buckets.map((b) => ({ id: b, name: b })), loading: buckets.isPending }}
      known={field.value ? [{ id: field.value, name: field.value }] : []}
      value={field.value || null}
      onChange={(b) => field.onChange(b ?? "")}
    />
  );
}
