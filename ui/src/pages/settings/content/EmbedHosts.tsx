import { Check, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import type { Risk } from "@/lib/settings";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import type { SectionPlan } from "../section/meet";
import { Beside, Lines, Section } from "../section/Section";
import { Texts } from "../section/Texts";
import { useSection } from "../section/useSection";
import { bareHost, covers, hostProblem } from "./hosts";

interface Form {
  hosts: string[];
}

interface Facts {
  hosts: { host: string; assets: number }[];
  assets: number;
  /** Assets that are still being looked through. */
  unread: number;
}

const MOST = 50;
const COUNTING_MS = 2000;

const OFTEN: { name: string; hosts: string[] }[] = [
  { name: "Wistia", hosts: ["fast.wistia.net", "fast.wistia.com"] },
  { name: "YouTube", hosts: ["www.youtube-nocookie.com", "www.youtube.com"] },
  { name: "Vimeo", hosts: ["player.vimeo.com"] },
  { name: "Google Maps", hosts: ["www.google.com"] },
  { name: "Loom", hosts: ["www.loom.com"] },
];

/** These do not let themselves be shown inside an asset: a link stands there. */
const AS_LINK = /(^|\.)(youtube(-nocookie)?|vimeo)\.com$/;

const allowed = (list: string[], host: string) => list.some((entry) => covers(entry, host));

function risksOf({ hosts: was }: Form, { hosts: now }: Form, facts: Facts | undefined): Risk[] {
  const lost = (facts?.hosts ?? []).filter((h) => allowed(was, h.host) && !allowed(now, h.host) && !AS_LINK.test(h.host));
  const assets = lost.reduce((sum, h) => sum + h.assets, 0);
  if (now.length === 0 && was.length > 0) {
    return [{ title: "Allow no website at all?", text: `Content of other websites is blocked in every asset.${assets ? ` ${plural(assets, "asset shows", "assets show")} some now.` : ""}`, act: "Allow none" }];
  }
  if (assets === 0) return [];
  return [removing(lost, assets, Boolean(facts?.unread))];
}

function removing(lost: Facts["hosts"], assets: number, more: boolean): Risk {
  const [one, others] = lost;
  // An asset with two of them is counted twice.
  const about = others ? "Up to " : more ? "At least " : "";
  return {
    title: `Remove ${others ? plural(lost.length, "website") : one!.host}?`,
    text: `${about}${plural(assets, "asset shows", "assets show")} content from ${others ? "them" : "it"}. There is an empty place in ${assets === 1 ? "it" : "each"} after you save.`,
    act: "Remove and save",
  };
}

const PLAN: SectionPlan<Partial<Form>, Form, Facts> = {
  id: "embed-hosts",
  path: "/settings/embed-hosts",
  fields: [{ id: "hosts", label: "Websites" }],
  read: (s) => ({ hosts: (s.hosts ?? []).map(bareHost) }),
  write: (f) => f,
  risks: risksOf,
  again: (view) => (view?.facts?.unread ? COUNTING_MS : false),
};

export function EmbedHosts() {
  const s = useSection(PLAN);
  return (
    <Section
      of={s}
      title="Embed hosts"
      about="Websites whose content, such as a video, can be shown inside an asset. This counts in the portal and on shared links."
      trouble={s.was?.hosts.length === 0 && s.form?.hosts.length === 0 && <><b>The list is empty.</b> No asset can show content of another website.</>}
      side={<Used facts={s.facts} failed={s.factsFailed} list={s.was?.hosts ?? []} />}
    >
      {(form) => (
        <SettingsGroup>
          <Setting {...s.setting("hosts")} wide>
            <Texts
              {...s.on("hosts")}
              one="website"
              max={MOST}
              placeholder="player.example.com"
              check={hostProblem}
              fix={bareHost}
              help="Only addresses with https. An address such as *.example.com allows every subdomain. If the list is empty, no asset can show another website."
            />
            {!s.section.still && <Often list={form.hosts} onChange={(hosts) => s.set({ hosts })} />}
          </Setting>
          {[...form.hosts, ...(s.facts?.hosts ?? []).map((h) => h.host)].some((h) => AS_LINK.test(h)) && (
            <div className="col-span-full"><Note><b>YouTube and Vimeo do not play inside an asset.</b> The asset shows a picture with a link, and the video opens in a new tab.</Note></div>
          )}
        </SettingsGroup>
      )}
    </Section>
  );
}

function Often({ list, onChange }: { list: string[]; onChange: (hosts: string[]) => void }) {
  const add = ({ name, hosts }: (typeof OFTEN)[number]) => {
    const missing = hosts.filter((h) => !list.includes(h));
    if (list.length + missing.length > MOST) {
      toast({ text: `There is no room. The list can have up to ${MOST} websites.` });
      return;
    }
    onChange([...list, ...missing]);
    toast({ text: `${name} is added. Save to allow it`, undo: () => onChange(list) });
  };
  return (
    <div role="group" aria-label="Often used" className="mt-2 grid gap-1">
      <span className="font-semibold">Often used</span>
      <div className="flex flex-wrap gap-1.5">
        {OFTEN.map((o) => {
          const has = o.hosts.every((h) => list.includes(h));
          return <Button key={o.name} type="button" variant="outline" reason={has ? "It is in the list" : undefined} onClick={() => add(o)}>{has ? <Check aria-hidden /> : <Plus aria-hidden />}{o.name}</Button>;
        })}
      </div>
    </div>
  );
}

/** What assets ask for now, and what they do not get. */
function Used({ facts, failed, list }: { facts?: Facts; failed: boolean; list: string[] }) {
  const hosts = facts?.hosts ?? [];
  const shown = hosts.filter((h) => allowed(list, h.host) || AS_LINK.test(h.host));
  const missing = hosts.filter((h) => !shown.includes(h));
  const counting = Boolean(facts?.unread);
  const lines = (all: Facts["hosts"]) => <Lines lines={all.map((h) => ({ id: h.host, title: h.host, text: `${counting ? "At least " : ""}${plural(h.assets, "asset")}` }))} />;
  return (
    <>
      {missing.length > 0 && <Beside title="Not shown now"><p>These assets ask for a website that is not in the list.</p>{lines(missing)}</Beside>}
      {(shown.length > 0 || missing.length === 0) && (
        <Beside title="Used now" failed={failed}>
          {shown.length > 0 ? lines(shown) : <p>{counting ? "The assets are still being looked through." : "No asset shows another website."}</p>}
        </Beside>
      )}
    </>
  );
}
