import { ChartColumn } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Avatar } from "@/components/ui/avatar";
import { Status, StatusWords } from "@/components/ui/status";
import { CopyId, Count, Fact, Facts, Gap, ItemLink, TagList, When, Who } from "@/components/ui/values";
import { STATUS_WORDS } from "@/lib/status";
import { sayDuration } from "@/lib/values";
import { formatBytes } from "@/lib/format";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const NOW = new Date(2026, 11, 22, 16, 10);
const back = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000);

export const values: GalleryEntry = {
  id: "values",
  title: "Statuses, people, dates and other values",
  covers: ["status", "values", "badge", "avatar"],
  use: "The small things people read most: did it work, who did it, when, how big. One way to write each, everywhere. The reason stands beside a status whenever it is not good news.",
  avoid: "A status is never used for a kind, such as “Dashboard”. A tag is only for words people chose themselves. An identifier is never used as a name.",
  specimens: [
    {
      name: "Every status word",
      show: () => (
        <div className="grid w-full gap-5 md:grid-cols-2">
          {STATUS_WORDS.map((g) => (
            <section key={g.group}>
              <h3 className="mb-1 font-semibold">{g.group}</h3>
              <ul>{g.words.map((s) => <li key={s.word} className="border-b py-1.5"><Status word={s.word} /></li>)}</ul>
            </section>
          ))}
        </div>
      ),
    },
    {
      name: "With the reason",
      show: () => (
        <div className="grid justify-items-start gap-2">
          <Status word="Failed" why="the warehouse did not answer" />
          <Status word="Completed with problems" why="2 of 140 files" />
          <Status word="Failed" why={`${LONG_NAME} did not answer within the time it was given`} />
          <StatusWords words={["Running", "Done", "Completed with problems", "Failed"]} />
        </div>
      ),
    },
    {
      name: "People",
      show: () => (
        <Facts className="w-full">
          <Fact label="Someone here"><Who name="Priya Shah" email="priya@example.com" /></Fact>
          <Fact label="You"><Who name="Alex Rivera" email="alex@example.com" you /></Fact>
          <Fact label="No name given"><Who email="r.okafor@example.com" /></Fact>
          <Fact label="Another alphabet"><Who name="王小明" email="xm@example.com" /></Fact>
          <Fact label="Written right to left"><Who name="ليلى حداد" email="layla@example.com" /></Fact>
          <Fact label="Two with one name"><Who name="Sam Lee" email="sam.lee@example.com" showEmail /></Fact>
          <Fact label="The longest name"><Who name={LONG_NAME} email="long@example.com" /></Fact>
          <Fact label="No spaces"><Who name={LONG_WORD} email="word@example.com" /></Fact>
          <Fact label="A guest"><Who email="guest@example.org" kind="guest" /></Fact>
          <Fact label="Invited"><Who email="new@example.org" kind="invited" /></Fact>
          <Fact label="Left"><Who name="Jo Park" email="jo@example.com" kind="left" /></Fact>
          <Fact label="Deleted"><Who kind="deleted" /></Fact>
          <Fact label="A persona"><Who name="Store managers" kind="persona" people={12} /></Fact>
          <Fact label="An automation"><Who name="Every night at 2:00" email="priya@example.com" kind="automation" /></Fact>
          <Fact label="Using an assistant"><Who name="Jordan Lee" email="jordan@example.com" kind="assistant" /></Fact>
          <Fact label="The portal itself"><Who kind="portal" /></Fact>
        </Facts>
      ),
    },
    {
      name: "Dates, numbers and gaps",
      show: () => (
        <Facts className="w-full">
          <Fact label="Just now"><When at={back(0)} now={NOW} /></Fact>
          <Fact label="Today"><When at={back(190)} now={NOW} /></Fact>
          <Fact label="Last year"><When at={back(600_000)} now={NOW} /></Fact>
          <Fact label="How long">{sayDuration(200_000)}</Fact>
          <Fact label="A large number"><Count n={14_820_344} /></Fact>
          <Fact label="File size">{formatBytes(2.4e6)}</Fact>
          <Fact label="Counted, and none">0</Fact>
          <Fact label="Has not happened"><Gap kind="never" /></Fact>
          <Fact label="Nobody filled it in"><Gap kind="none">Not set</Gap></Fact>
          <Fact label="Not found out"><Gap kind="unknown" why="The warehouse did not say. It is asked again tonight." /></Fact>
          <Fact label="Not for you"><Gap kind="hidden" why="Only the owner and administrators can see this." /></Fact>
          <Fact label="Identifier"><CopyId id="ast_01jf8q2m7x4kv9tn3b6wz5rhce" what="the identifier" /></Fact>
        </Facts>
      ),
    },
    {
      name: "Links and tags",
      show: () => (
        <div className="grid justify-items-start gap-2">
          <ItemLink icon={ChartColumn} name="Weekly sales by store" href="#sales" onOpen={() => {}} />
          <ItemLink name={LONG_NAME} href="#long" />
          <ItemLink name="Spring sale" href="#gone" state="deleted" />
          <ItemLink name="" href="#closed" state="closed" />
          <TagList tags={["stores", "weekly", LONG_WORD, "sales", "finance", "district-4", "holiday", "returns"]} onOpen={() => {}} />
          <TagList tags={[]} />
        </div>
      ),
    },
    {
      name: "On pages not yet redesigned",
      show: () => (
        <>
          {(["default", "secondary", "outline", "muted", "success", "warning", "danger", "info", "destructive"] as const).map((v) => <Badge key={v} variant={v}>{v}</Badge>)}
          <Avatar tint="bg-muted text-foreground" size={22} label="Priya Shah">PS</Avatar>
        </>
      ),
    },
  ],
};
