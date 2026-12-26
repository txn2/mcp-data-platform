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
    return [{ title: "Block all embedded content?", text: `Assets can no longer show content from other websites.${assets ? ` ${plural(assets, "asset shows", "assets show")} some now.` : ""}`, act: "Block all" }];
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
    text: `${about}${plural(assets, "asset shows", "assets show")} content from ${others ? "them" : "it"}. That content disappears when you save.`,
    act: "Remove and save",
  };
}

const PLAN: SectionPlan<Partial<Form>, Form, Facts> = {
  id: "embed-hosts",
  path: "/settings/embed-hosts",
  fields: [{ id: "hosts", label: "Allowed websites" }],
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
      title="Embedded content"
      about="Websites whose content, such as videos, can be shown inside assets, in the portal and on shared links."
      trouble={s.was?.hosts.length === 0 && s.form?.hosts.length === 0 && <><b>No websites are allowed.</b> Assets cannot show content from other websites.</>}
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
              help="Only https addresses. Use *.example.com to allow every subdomain. If the list is empty, assets cannot show content from other websites."
            />
            {!s.section.still && <Often list={form.hosts} onChange={(hosts) => s.set({ hosts })} />}
          </Setting>
          {[...form.hosts, ...(s.facts?.hosts ?? []).map((h) => h.host)].some((h) => AS_LINK.test(h)) && (
            <div className="col-span-full"><Note><b>YouTube and Vimeo videos do not play inside assets.</b> The asset shows a preview image, and the video opens in a new tab.</Note></div>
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
      toast({ text: `The list is full. The limit is ${MOST} websites.` });
      return;
    }
    onChange([...list, ...missing]);
    toast({ text: `${name} was added. Save to allow it`, undo: () => onChange(list) });
  };
  return (
    <div role="group" aria-label="Suggested websites" className="mt-2 grid gap-1">
      <span className="font-semibold">Suggested websites</span>
      <div className="flex flex-wrap gap-1.5">
        {OFTEN.map((o) => {
          const has = o.hosts.every((h) => list.includes(h));
          return <Button key={o.name} type="button" variant="outline" reason={has ? "Already in the list" : undefined} onClick={() => add(o)}>{has ? <Check aria-hidden /> : <Plus aria-hidden />}{o.name}</Button>;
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
      {missing.length > 0 && <Beside title="Blocked content"><p>These assets include content from websites that are not in the list.</p>{lines(missing)}</Beside>}
      {(shown.length > 0 || missing.length === 0) && (
        <Beside title="In use" failed={failed}>
          {shown.length > 0 ? lines(shown) : <p>{counting ? "Checking assets…" : "No assets show content from other websites."}</p>}
        </Beside>
      )}
    </>
  );
}
