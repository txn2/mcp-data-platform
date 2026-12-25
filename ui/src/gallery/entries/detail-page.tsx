import { useState } from "react";
import { ExternalLink, GitBranch, Link, Share2, Star, Trash2 } from "lucide-react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu, SplitButton } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { DetailPage, type DetailPageProps, type DetailTab } from "@/components/ui/detail";
import { EditFact, SideFact, type EditFactProps } from "@/components/ui/detail-fact";
import { DetailRows, SideCard, SideLinks, type Need } from "@/components/ui/detail-parts";
import { StepButtons } from "@/components/ui/list-sheet";
import { Note } from "@/components/ui/say";
import { Separator } from "@/components/ui/separator";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { CopyId, When } from "@/components/ui/values";
import { ChangedMeanwhile } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const wait = () => new Promise<void>((done) => setTimeout(done, 400));
const say = (what: string) => () => toast({ text: `This would open “${what}”.` });
const ago = (hours: number) => <When at={new Date(Date.now() - hours * 3_600_000)} />;

const ABOUT = "Helps people find the nearest open store, its hours and what it has in stock. Used by the website and by staff on the phone.";
const PEOPLE = ["Priya Shah", "Jordan Lee", "Sam Ortiz"];
const NEEDS: Need[] = [
  { id: "release", title: "Jordan Lee asks to release version 15 to live.", text: "It changes 4 pages.", act: "Look at it", onAct: say("Version 15") },
  { id: "cert", title: "help.example.com stops being secure in 6 days.", text: "Its owner has to renew the certificate.", trouble: true, act: "Show how", onAct: say("Certificates") },
  ...PEOPLE.map((name, i) => ({ id: name, title: `Question ${i + 1} from ${name}.`, text: "Is this still right for the north stores?", act: "Answer", onAct: say(name) })),
];

type Saves = "yes" | "fails" | "clash";

/** A fact that is kept here, and is refused or was changed by somebody else when asked to be. */
function Fact({ start, saves = "yes", ...rest }: { start: string; saves?: Saves } & Pick<EditFactProps<string>, "label" | "add" | "canEdit" | "children" | "prose">) {
  const [value, setValue] = useState(start);
  return (
    <EditFact
      {...rest}
      value={value}
      show={(v) => v}
      onTheirs={setValue}
      onSave={async (next, over) => {
        await wait();
        if (saves === "fails") throw new Error("the connection dropped");
        if (saves === "clash" && !over) throw new ChangedMeanwhile("Jordan’s new words, saved while you were typing.", "Jordan Lee");
        setValue(next);
      }}
    />
  );
}

function About({ text, canEdit = true, saves }: { text: string; canEdit?: boolean; saves?: Saves }) {
  return (
    <Fact label="Description" add="Add a description" start={text} canEdit={canEdit} saves={saves} prose>
      {(draft, change) => <TextAreaField label="Description" rows={4} max={2000} value={draft} onChange={change} />}
    </Fact>
  );
}

function SiteFacts({ canEdit = true, empty = false, long = false }: { canEdit?: boolean; empty?: boolean; long?: boolean }) {
  return (
    <>
      <SideCard>
        <Fact label="Owner" add="Add an owner" start={long ? LONG_WORD : "Priya Shah"} canEdit={canEdit}>
          {(draft, change) => <ListField label="Owner" required value={draft} onChange={change} options={[...new Set([draft, ...PEOPLE])].map((p) => ({ value: p, label: p }))} />}
        </Fact>
        <Fact label="Tags" add="Add tags" start={empty ? "" : "weekly, stores"} canEdit={canEdit}>
          {(draft, change) => <TextField label="Tags" help="With a comma between them." value={draft} onChange={change} />}
        </Fact>
        <SideFact label="Main address"><CopyId id="www.example.com" what="the address" /></SideFact>
        <SideFact label="Created">Mar 3, 2026 by Sam Ortiz</SideFact>
        <Fact label="Tell when it goes offline" add="Add who is told" start="" canEdit={canEdit}>
          {(draft, change) => <TextField label="Tell when it goes offline" value={draft} onChange={change} />}
        </Fact>
      </SideCard>
      {!empty && <SideLinks title="Used in" onAll={say("Used in")} links={["Weekly report by email", "Shift planner", long ? LONG_NAME : "Store openings", "Opening hours"].map((name, i) => ({ id: name, name, kind: ["Automation", "Application", "Project", "Asset"][i]!, href: "#used", onOpen: say(name) }))} />}
    </>
  );
}

const releases = (count: number) => Array.from({ length: count }, (_, i) => ({ id: `v${i}`, title: `Version ${14 - i}`, text: "New opening hours for the holidays · Priya Shah", side: ago(74 + i * 190), href: "#release", onOpen: say(`Version ${14 - i}`) }));

const overview = (
  <>
    <SectionCard title="Environments" action={<Button type="button" variant="outline">Add one</Button>}>
      <DetailRows rows={[
        { id: "live", title: "live", text: "Version 14 · online", side: "4,120 visits today", href: "#live", onOpen: say("live") },
        { id: "staging", title: "staging", text: "It did not start: a file is missing", side: "no visits", trouble: true, href: "#staging", onOpen: say("staging") },
      ]} />
    </SectionCard>
    <SectionCard title="Last releases"><DetailRows rows={releases(2)} /></SectionCard>
    <SectionCard title="How it is built" collapsible defaultOpen={false} summary="With the file site.json"><p>Every page is drawn from the files of its version.</p></SectionCard>
  </>
);

const TABS: DetailTab[] = [
  { id: "overview", label: "Overview", content: overview },
  { id: "releases", label: "Releases", count: 14, content: <SectionCard title="Releases"><DetailRows rows={releases(8)} /></SectionCard> },
  ...["Traffic", "Domains", "Branches", "Files", "Access", "History"].map((label, i) => ({ id: label, label, count: [0, 3, 2][i], content: <Note>What “{label}” shows is drawn with its own page.</Note> })),
];

const actions = (
  <>
    <Button type="button" variant="outline" className="max-md:hidden" onClick={say("New branch")}><GitBranch aria-hidden />New branch</Button>
    <Button type="button" variant="outline" className="max-md:hidden" onClick={say("the site")}><ExternalLink aria-hidden />Open the site</Button>
    <SplitButton menuLabel="Release to another environment" groups={[[{ id: "staging", label: "staging", hint: "Shows version 15 already", onSelect: say("staging") }]]} onClick={say("Release to live")}>Release to live</SplitButton>
    <ActionMenu
      label="More for this site"
      groups={[[{ id: "link", label: "Copy link", icon: Link, onSelect: say("Copy link") }, { id: "share", label: "Share…", icon: Share2, onSelect: say("Share") }]]}
      destructive={[{ id: "delete", label: "Delete the site…", icon: Trash2, onSelect: say("Delete") }]}
    />
  </>
);

function Site(props: Partial<DetailPageProps>) {
  const [tab, setTab] = useState("overview");
  return (
    <div className="w-full">
      <DetailPage
        crumbs={[{ label: "Sites", onOpen: say("Sites") }]}
        within
        name="Store finder"
        word="site"
        status={{ word: "Online" }}
        line={<><span>Version 14, released 3 days ago</span><span>Owner: Priya Shah</span></>}
        actions={actions}
        about={<About text={ABOUT} />}
        facts={<SiteFacts />}
        mainFact="Owner Priya Shah"
        tabs={TABS}
        tab={tab}
        onTab={setTab}
        {...props}
      />
    </div>
  );
}

function Facts() {
  const field = (label: string) => (draft: string, change: (v: string) => void) => <TextField label={label} required max={60} value={draft} onChange={change} />;
  return (
    <div className="grid w-full max-w-100 gap-3">
      <Fact label="Name" add="Add a name" start="Store finder" canEdit>{field("Name")}</Fact>
      <Fact label="Region" add="Add a region" start="" canEdit>{field("Region")}</Fact>
      <Separator />
      <Fact label="Main color" add="Add a color" start="Blue" canEdit saves="fails">{field("Main color")}</Fact>
      <Fact label="Short name" add="Add a short name" start="finder" canEdit saves="clash">{field("Short name")}</Fact>
      <Fact label="Language" add="Add a language" start="English" canEdit={false}>{field("Language")}</Fact>
    </div>
  );
}

function Ways() {
  return (
    <Tabs defaultValue="page">
      <TabsList look="choice" aria-label="How to see the file">
        <TabsTrigger value="page">Page</TabsTrigger>
        <TabsTrigger value="source">Source</TabsTrigger>
        <TabsTrigger value="changes">Changes <span className="text-muted-foreground">3</span></TabsTrigger>
        <TabsTrigger value="old" disabled>Old</TabsTrigger>
      </TabsList>
      <TabsContent value="page">The page as visitors see it.</TabsContent>
      <TabsContent value="source">The text it is made from.</TabsContent>
      <TabsContent value="changes">What changed since the last release.</TabsContent>
    </Tabs>
  );
}

/** One after the other, each on its own page. */
function OneAfterAnother() {
  const [at, setAt] = useState(1);
  return <Site name={PEOPLE[at]!} status={undefined} facts={undefined} tabs={undefined} about="J and K go through them too." actions={<StepButtons steps={{ at, total: PEOPLE.length, onStep: (by) => setAt(at + by) }} />} />;
}

export const detailPage: GalleryEntry = {
  id: "detail-page",
  title: "Detail pages",
  covers: ["detail", "detail-fact", "detail-parts", "card", "separator", "tabs"],
  use: "For one thing that has its own address. The first screen says what it is, whether it works, what waits for the reader and what can be done. What people come for is the first tab.",
  avoid: "Not for a quick look from a list: use the drawer. Not for a page that is only settings: use the settings page.",
  specimens: [
    { name: "One thing", show: () => <Site within={false} marks={<Button type="button" variant="ghost" size="icon" aria-label="Star" onClick={say("your favorites")}><Star aria-hidden /></Button>} needs={NEEDS.slice(0, 2)} /> },
    { name: "Something is wrong, and much waits", show: () => <Site name={LONG_NAME} needs={NEEDS} status={{ word: "Offline", tone: "bad", why: "Visitors have seen a message since yesterday, 4:12 PM" }} about={<About text={`${ABOUT} `.repeat(6)} />} facts={<SiteFacts long />} mainFact={`Owner ${LONG_WORD}`} /> },
    { name: "New, with nothing filled in", show: () => <Site name="Q" status={{ word: "New", tone: "wait", why: "Created just now by you" }} about={<About text="" />} facts={<SiteFacts empty />} tabs={undefined}><Note>Nothing is released yet. Visitors see an empty page until the first release.</Note></Site> },
    { name: "Only to look at", show: () => <Site name="Shift planner" notice={<Note>This site has a new address, and the old one still works.</Note>} actions={<Button type="button" variant="outline"><ExternalLink aria-hidden />Open the site</Button>} about={<About text={ABOUT} canEdit={false} />} facts={<SiteFacts canEdit={false} empty />} /> },
    { name: "Changing a fact", show: () => <Facts /> },
    { name: "A few ways to see one thing", show: () => <Ways /> },
    { name: "One after the other", show: () => <OneAfterAnother /> },
    { name: "Loading", show: () => <Site name="Opening hours" load="loading" /> },
    { name: "Did not load", show: () => <Site name="Price list" load="failed" onAgain={() => {}} /> },
    { name: "Deleted", show: () => <Site name="Holiday page" gone={{ kind: "deleted", by: "Priya Shah deleted it yesterday." }} /> },
    { name: "Not yours, or not there", show: () => <Site gone={{ kind: "closed" }} /> },
  ],
};
