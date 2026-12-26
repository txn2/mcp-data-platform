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
    { id: "max_zoom", label: "Detail", say: (z: string) => `${z}, ${sayDetail(Number(z))}` },
    { id: "allowed_origins", label: "Other websites that may show these maps", say: (all: string[]) => all.join(", ") || "none" },
    { id: "kept", label: "Kept in", from: "s3_connection", noUsual: true, say: (k: Form["kept"]) => (k === "own" ? "the storage of this portal" : "another storage connection") },
    { id: "s3_connection", label: "Storage connection", noUsual: true },
    { id: "bucket", label: "Bucket", noUsual: true, say: (b: string) => b || "the usual one" },
    { id: "source", label: "Map data", from: "source_url", noUsual: true, say: (k: Form["source"]) => (k === "own" ? "a file that you host" : "the newest public map") },
    { id: "source_url", label: "Address of the file", noUsual: true },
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
  if (was.enabled && !now.enabled) risks.push({ title: "Turn off the streets?", text: `Maps in assets have no streets behind them until it is on again.${regions.length ? ` ${regions.length === 1 ? "The region stays" : `The ${plural(regions.length, "region")} stay`}.` : ""}`, act: "Turn it off" });
  if (regions.length > 0 && placeOf(was) !== placeOf(now)) risks.push({ title: "Keep the files somewhere else?", text: "New regions go to the new place. The ones you have stay where they are, and go on working, until you refresh them.", act: "Change it" });
  return risks;
}

function sayOff(regions: MapRegion[]): string {
  if (regions.length === 0) return "";
  const fetching = regions.filter((r) => r.state === "fetching").map((r) => `${r.name} is still fetched to its end. `);
  return `${plural(regions.length, "region")} ${regions.length === 1 ? "is" : "are"} kept. ${fetching.join("")}${fetching.length ? "No other region is fetched." : "No region is fetched."}`;
}

/** Off, and nobody is turning it on. */
const isOff = ({ was, form }: { was?: Form; form?: Form }) => was?.enabled === false && form?.enabled === false;

const sayTrouble = (on: boolean | undefined, trouble: string | undefined) => on && trouble && <><b>{trouble}.</b> The reason is beside {/^(One|1) /.test(trouble) ? "it" : "each of them"}.</>;

export function Maps() {
  const s = useSection(PLAN);
  const { was, form: now } = s;
  const { regions = [], presets = [], settings } = s.view?.settings ?? {};
  const still = s.section.still !== undefined;
  return (
    <Section
      of={{ ...s, section: { ...s.section, risks: risksOf(was, now, regions) } }}
      title="Maps"
      about="The streets behind the maps in assets. Every region is a copy that this portal keeps, so a map asks no other website."
      trouble={sayTrouble(was?.enabled, s.view?.attention)}
      note={!still && isOff(s) && <><b>Streets are turned off.</b> {sayOff(regions)}</>}
    >
      {(form) => (
        <>
          <Regions regions={regions} presets={presets} on={was?.enabled === true} still={still} />
          <SettingsGroup title="Settings for all regions">
            <Setting {...s.setting("enabled")} wide>
              <SwitchField {...s.on("enabled")} help="When this is off, maps in assets have no streets behind them. Nothing is deleted." />
            </Setting>
            <Setting {...s.setting("max_zoom")} wide>
              <ListField {...s.on("max_zoom")} required options={ZOOMS} help="Each step makes a region about twice as large. People can zoom in further than this, without new details." />
              <DetailPicture zoom={Number(form.max_zoom)} />
              {form.max_zoom !== was?.max_zoom && <p className="text-xs text-muted-foreground">Regions that you have keep their detail until you refresh them.</p>}
            </Setting>
            <Setting {...s.setting("allowed_origins")} wide>
              <Texts {...s.on("allowed_origins")} one="website" max={50} placeholder="www.example.com" check={siteProblem} fix={bareHost} help="Your own sites and this portal always may. An address such as *.example.com allows every subdomain, and not example.com itself." />
            </Setting>
          </SettingsGroup>
          <Files s={s} form={form} resolved={settings?.resolved_bucket} />
        </>
      )}
    </Section>
  );
}

function fileProblem(text: string): string {
  if (!/^https?:\/\/[^\s/]+\/\S+$/.test(text.trim())) return "It has to be a whole address, such as https://files.example.com/planet.pmtiles.";
  return /\.pmtiles(\?|$)/.test(text.trim()) ? "" : "The file has to end in .pmtiles.";
}

function Files({ s, form, resolved }: { s: SectionOf<Settings, Form>; form: Form; resolved?: string }) {
  const same = s.was !== undefined && placeOf(s.was) === placeOf(form);
  const bucket = (same && resolved) || form.bucket.trim();
  return (
    <SettingsGroup title="Where the files are and where they come from">
      <Setting {...s.setting("kept")} wide>
        <RadioField beside {...s.on("kept")} onChange={(kept) => s.set({ kept, bucket: kept === s.was?.kept ? s.was.bucket : "" })} options={[{ value: "own", label: "The storage of this portal" }, { value: "other", label: "Another storage connection" }]} />
      </Setting>
      {form.kept === "other" && (
        <Setting {...s.setting("s3_connection")}>
          <PickOneField {...s.on("s3_connection")} required missing="Choose the connection." source={STORAGE} known={knownConnection(form.s3_connection)} onChange={(s3_connection) => s.set({ s3_connection, bucket: "" })} />
        </Setting>
      )}
      <Setting {...s.setting("bucket")}><Bucket {...s.on("bucket")} connection={form.kept === "other" ? form.s3_connection : null} own={form.kept === "own"} /></Setting>
      <div className="col-span-full grid gap-0.5">
        <span className="font-semibold">Your own map file</span>
        <span className="wrap-anywhere">
          Put a file that ends in .pmtiles into the folder <code className="font-mono text-code">{FOLDER}</code> of the bucket {bucket && <b>{bucket}</b>}{!bucket && "above"}. It becomes a region with the name of the file. This also works without internet.
        </span>
      </div>
      <Setting {...s.setting("source")} wide>
        <RadioField
          beside
          {...s.on("source")}
          options={[{ value: "newest", label: "The newest public map", help: "OpenStreetMap, made new every day." }, { value: "own", label: "A file that you host", help: "For a network without internet, or your own map." }]}
          under={{ own: <Setting {...s.setting("source_url")} wide><TextField {...s.on("source_url")} required missing="Type the address of the file." max={2000} example="https://files.example.com/planet.pmtiles" check={fileProblem} /></Setting> }}
        />
      </Setting>
    </SettingsGroup>
  );
}

/** The buckets of the connection by name. Where it does not list them, the name is typed. */
function Bucket({ connection, own, ...field }: { label: string; value: string; onChange: (value: string) => void; connection: string | null; own: boolean }) {
  const buckets = useBuckets(connection);
  if (own) return <TextField {...field} max={63} help="Leave it empty for the bucket of the portal’s own files." />;
  if (!connection) return <TextField {...field} required reason="Choose the connection first" />;
  if (buckets.isError) return <TextField {...field} required missing="Type the name of the bucket." max={63} help="This connection does not say which buckets it has. Type the name." />;
  return (
    <PickOneField
      {...field}
      required
      missing="Choose the bucket."
      source={{ word: ["bucket", "buckets"], placeholder: "Search the buckets", items: buckets.data?.buckets.map((b) => ({ id: b, name: b })), loading: buckets.isPending }}
      known={field.value ? [{ id: field.value, name: field.value }] : []}
      value={field.value || null}
      onChange={(b) => field.onChange(b ?? "")}
    />
  );
}
