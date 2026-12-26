import { useState } from "react";

import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { GoTo } from "../section/go";
import { Named } from "../section/Named";
import type { SectionPlan } from "../section/meet";
import { PLACES } from "../section/places";
import { toldOf, type Told } from "../section/say";
import { Beside, Lines, Section } from "../section/Section";
import { ToldNow } from "../section/ToldNow";
import { nobodyRisk, useAlert } from "../section/useAlert";
import { WhoIsTold } from "../section/WhoIsTold";

interface Settings extends Partial<Told> {
  acknowledge_author?: boolean;
}

interface Form extends Told {
  acknowledge_author: boolean;
}

interface Posts {
  posts: number;
  unanswered: number;
  newest_unanswered?: { id: string; text: string; by: string; at: string };
}

const PLAN: SectionPlan<Settings, Form, Posts> = {
  id: "general-feedback",
  path: "/settings/general-feedback",
  fields: [{ id: "acknowledge_author", label: "Email the writer that the post has arrived" }],
  read: (s) => ({ ...toldOf(s), acknowledge_author: Boolean(s.acknowledge_author) }),
  write: (f) => f,
  risks: (was, now) => nobodyRisk(was, now, "Nobody is told about new posts, and only administrators can change their status."),
};

export function GeneralFeedback() {
  const s = useAlert(PLAN);
  const attention = s.view?.attention;
  return (
    <Section
      of={s}
      title="General feedback"
      about="What people write to General feedback in the Inbox: who hears about it, and whether the writer gets an answer."
      actions={<GoTo to={PLACES.feedback} variant="outline">Open General feedback</GoTo>}
      trouble={
        (s.nobody && <><b>A new post reaches nobody.</b>{!s.section.still && " Choose somebody under “Who is told”."}</>) ||
        (attention && <><b>{attention}.</b> Nobody of those who are chosen can be reached now. Choose somebody else as well.</>)
      }
      side={<><ToldNow {...s.toldNow} /><Posted facts={s.facts} failed={s.factsFailed} /></>}
    >
      {() => (
        <>
          <WhoIsTold
            {...s.who()}
            kind="Feedback"
            about="The people here also hear about every reply. They can change the status of each post, for example to Done."
            more="A channel gets each new post, but no replies."
          />
          <SettingsGroup title="What the writer gets">
            <Setting {...s.setting("acknowledge_author")} wide>
              <SwitchField {...s.on("acknowledge_author")} help="The email says that the people who handle feedback have the post. It does not name them. It is sent only when somebody was told about the post." />
              <Receipt />
            </Setting>
          </SettingsGroup>
        </>
      )}
    </Section>
  );
}

/** What the writer reads, before it is turned on. */
function Receipt() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the email" : "Show the email"}</Button></div>
      {open && (
        <div className="grid gap-1 rounded-md border bg-muted p-3">
          <p className="text-xs text-muted-foreground">Subject</p>
          <p className="font-semibold">Your feedback was received: &quot;The store list is missing two stores&quot;</p>
          <p className="text-xs text-muted-foreground">Text</p>
          <p>Your post to the General channel was sent to the people who handle feedback. You&apos;ll get an email when someone replies.</p>
        </div>
      )}
    </>
  );
}

function Posted({ facts, failed }: { facts?: Posts; failed: boolean }) {
  const newest = facts?.newest_unanswered;
  return (
    <Beside title="Posts in the last 30 days" failed={failed}>
      {facts?.posts ? <p><b>{sayCount(facts.posts)}</b>, {facts.unanswered ? sayCount(facts.unanswered) : "none"} without an answer.</p> : <p>None.</p>}
      {newest && <Lines lines={[{ id: newest.id, title: newest.text, text: <>From <Named email={newest.by} />, <When at={newest.at} />. No answer yet</> }]} />}
    </Beside>
  );
}
