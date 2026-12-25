import type { ReactNode } from "react";

import { useAlikePages } from "@/api/portal/hooks/pages";
import { PickManyField } from "@/components/ui/picker";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { Writing, type WritingProps } from "../parts/Writing";
import { pagePath } from "./address";
import { headingsOf } from "./headings";
import { NewTabLink } from "./NewTabLink";
import { usePageTagSource } from "./usePageTagSource";
import { CHANGE_MAX, quoted, SUMMARY_MAX, TAGS_MAX, TEXT_MAX, TITLE_MAX } from "./words";
import type { Written } from "./written";

const KB = 1024;
const LONG_TEXT = 16 * KB;
const MANY_HEADINGS = 12;
const PAUSE = 400;

/** Pages with nearly this title, so that nobody writes one twice. */
function NearTitles({ title, was, except }: { title: string; was: string; except: string }) {
  const asked = useDebounced(title.trim(), PAUSE);
  const { data = [] } = useAlikePages(asked, except, asked !== was);
  if (data.length === 0 || asked === was) return null;
  return (
    <p role="status" className="text-muted-foreground">
      There is already {data.map((p, i) => <span key={p.id}>{i > 0 && (i === data.length - 1 ? " and " : ", ")}<NewTabLink to={pagePath(p.id)}>{quoted(p.title)}</NewTabLink></span>)}.
    </p>
  );
}

/** Assistants read a page whole, so one that says too much is found less well. */
function Size({ text }: { text: string }) {
  const headings = headingsOf(text).length;
  const size = new Blob([text]).size;
  if (headings <= MANY_HEADINGS && size <= LONG_TEXT) return null;
  return (
    <p className="text-muted-foreground">
      This page has {headings > MANY_HEADINGS ? plural(headings, "heading") : `${Math.round(size / KB)} KB of text`}. Assistants find the right part more easily when a page is about one thing. You can save it all the same.
    </p>
  );
}

type Shared = Pick<WritingProps<Written>, "title" | "draftKey" | "start" | "typed" | "fresh" | "onSend" | "onRead" | "onRefused" | "onDone" | "save">;

/** The fields of a page, the same for a new one and for one that is changed. */
export function PageForm({ page = "", top, ...rest }: Shared & { /** The page that is changed. */ page?: string; /** Said above the fields. */ top?: (value: Written) => ReactNode }) {
  const tags = usePageTagSource();
  const was = rest.start.value.title;
  return (
    <Writing<Written>
      {...rest}
      quiet
      label="Text"
      word="page"
      who="Shown to everyone who can open Knowledge, and to assistants."
      max={TEXT_MAX}
      refused="You can only read Knowledge now. Copy your text before you leave, and ask an administrator to let you write."
      read={(v) => [v.title, v.summary, v.text].filter(Boolean).join("\n\n")}
      before={(v, change) => (
        <>
          {top?.(v)}
          <div className="grid gap-1">
            <TextField label="Title" required missing="Give the page a title." example="What the page explains" max={TITLE_MAX} value={v.title} onChange={(title) => change({ title })} />
            <NearTitles title={v.title} was={page ? was : ""} except={page} />
          </div>
        </>
      )}
      under={(v) => <Size text={v.text} />}
      after={(v, change) => (
        <>
          <TextAreaField label="Summary" help="One or two sentences. People and assistants see them in the list and when they search." rows={2} max={SUMMARY_MAX} value={v.summary} onChange={(summary) => change({ summary })} />
          <PickManyField label="Tags" empty="Add a tag" max={TAGS_MAX} source={tags} value={v.tags} onChange={(chosen) => change({ tags: chosen })} />
          {page && <TextField label="What changed" help="Shown with this version in the page history." example="New prices for January" max={CHANGE_MAX} value={v.note} onChange={(note) => change({ note })} />}
        </>
      )}
    />
  );
}
