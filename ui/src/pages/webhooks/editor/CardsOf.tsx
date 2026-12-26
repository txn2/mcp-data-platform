import * as React from "react";

import type { SourceEditor } from "./context";
import { DatabaseCard, DatabaseExampleCard } from "./DatabaseCard";
import { EventsCard } from "./EventsCard";
import { LookCard } from "./LookCard";
import { MailboxCard } from "./MailboxCard";
import { serviceOf } from "./mailbox";
import { SenderCard } from "./SenderCard";
import { StepsCard } from "./StepsCard";
import { TakenCard } from "./TakenCard";
import { useLook } from "./useLook";

interface Cards {
  main: React.ReactNode;
  /** What is tried or done beside it. On a phone it follows right after. */
  aside?: React.ReactNode;
  rest?: React.ReactNode;
}

function Mailbox({ editor, children }: { editor: SourceEditor; children: (cards: Cards) => React.ReactNode }) {
  const [service, setService] = React.useState(() => serviceOf(editor.draft));
  const look = useLook(editor.saved?.name, editor.start, editor.draft, editor.imap);
  return children({ main: <MailboxCard service={service} onService={setService} />, aside: <LookCard look={look} service={service} />, rest: <TakenCard look={look.answer} service={service} /> });
}

/** The fields of each kind of source, in the one order that all of them have. */
export function CardsOf({ editor, example, children }: { editor: SourceEditor; example: React.ReactNode; children: (cards: Cards) => React.ReactNode }) {
  if (editor.kind === "imap") return <Mailbox editor={editor}>{children}</Mailbox>;
  if (editor.kind === "http") return children({ main: <SenderCard />, aside: <StepsCard />, rest: <>{example}<EventsCard /></> });
  return children(editor.kind === "postgres" ? { main: <DatabaseCard />, aside: <DatabaseExampleCard />, rest: <EventsCard /> } : { main: null });
}
