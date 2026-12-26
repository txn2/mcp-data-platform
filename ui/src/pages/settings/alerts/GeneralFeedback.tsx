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
  fields: [{ id: "acknowledge_author", label: "Send a receipt to the author" }],
  read: (s) => ({ ...toldOf(s), acknowledge_author: Boolean(s.acknowledge_author) }),
  write: (f) => f,
  risks: (was, now) => nobodyRisk(was, now, "No alerts are sent about new posts, and only administrators can change their status."),
};

export function GeneralFeedback() {
  const s = useAlert(PLAN);
  const attention = s.view?.attention;
  return (
    <Section
      of={s}
      title="General feedback"
      about="Who is notified about posts to General in the Inbox, and whether authors get a receipt."
      actions={<GoTo to={PLACES.feedback} variant="outline">Open General feedback</GoTo>}
      trouble={
        (s.nobody && <><b>New posts have no recipients.</b>{!s.section.still && " Add recipients below."}</>) ||
        (attention && <><b>{attention}.</b> None of the recipients can be reached. Add another recipient.</>)
      }
      side={<><ToldNow {...s.toldNow} /><Posted facts={s.facts} failed={s.factsFailed} /></>}
    >
      {() => (
        <>
          <WhoIsTold
            {...s.who()}
            kind="Feedback"
            about="Recipients are also notified about every reply. They can change the status of each post, for example to Done."
            more="Channels get new posts but not replies."
          />
          <SettingsGroup title="Receipt for the author">
            <Setting {...s.setting("acknowledge_author")} wide>
              <SwitchField {...s.on("acknowledge_author")} help="Confirms by email that the post was received. Recipients are not named. It is sent only if the post has at least one recipient." />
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
      <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide preview" : "Show preview"}</Button></div>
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
      {facts?.posts ? <p><b>{sayCount(facts.posts)}</b>, {facts.unanswered ? sayCount(facts.unanswered) : "none"} unanswered.</p> : <p>None.</p>}
      {newest && <Lines lines={[{ id: newest.id, title: newest.text, text: <>From <Named email={newest.by} />, <When at={newest.at} />. Unanswered</> }]} />}
    </Beside>
  );
}
