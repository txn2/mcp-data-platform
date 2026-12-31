import { useNotificationPrefs, type NotificationMode, type NotificationPrefs } from "@/api/portal/hooks/notifications";
import { Button } from "@/components/ui/button";
import { RadioMark } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { plural, sayHour } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { ACCOUNT_KIND, KINDS, MODES } from "./kinds";
import { Part } from "./Part";
import { SaveNote, type Save } from "./saves";
import { ALL, useEmailChoices, type Row } from "./useEmailChoices";

const keptFor = (days: number) => (days > 0 ? `All notifications stay in your Inbox for ${plural(days, "day")}.` : "All notifications appear in your Inbox.");

/** Which of what the person is told is also sent by email, and when (#631, #2906). */
export function Emails({ onNavigate }: { onNavigate: (path: string) => void }) {
  const prefs = useNotificationPrefs();
  const about = `Choose which notifications you also receive by email. ${keptFor(prefs.data?.inbox_retention_days ?? 0)}`;
  return (
    <Part id="emails" title="Email notifications" about={about} query={prefs} rows={8}>
      {(data) => (
        <>
          {!data.delivery_available && <NoMail onNavigate={onNavigate} />}
          <Choices prefs={data} />
        </>
      )}
    </Part>
  );
}

function NoMail({ onNavigate }: { onNavigate: (path: string) => void }) {
  const admin = useAuthStore((s) => s.isAdmin());
  return (
    <Note tone="warn" title="Email is not set up yet.">
      {admin ? "Set up a mail server to send email notifications." : "An administrator has to set up a mail server. Until then, notifications appear only in your Inbox."}
      {admin && <div className="mt-2"><Button type="button" variant="outline" onClick={() => onNavigate("/admin/settings/email")}>Set up email</Button></div>}
    </Note>
  );
}

interface Line {
  row: Row;
  name: string;
  what: string;
  mode?: NotificationMode;
  save?: Save;
  off: boolean;
  onChoose: (mode: NotificationMode) => void;
}

function Choices({ prefs }: { prefs: NotificationPrefs }) {
  const { modeOf, saves, choose } = useEmailChoices(prefs);
  const phone = useIsMobile();
  const line = (row: Row, name: string, what: string): Line => ({
    row, name, what, mode: modeOf(row), save: saves[row], off: !prefs.delivery_available, onChoose: (mode) => choose(row, mode),
  });
  const all = line(ALL, "All notifications", modeOf(ALL) ? "" : "The settings below differ.");
  const groups = KINDS.map((g) => ({ title: g.title, lines: g.kinds.map((k) => line(k.id, k.name, k.what)) }));
  const daily = prefs.daily_at ? sayHour(new Date(prefs.daily_at)) : "";
  return phone ? <AsList all={all} groups={groups} daily={daily} /> : <AsTable all={all} groups={groups} daily={daily} />;
}

interface Shown {
  all: Line;
  groups: { title: string; lines: Line[] }[];
  /** The hour of the daily email, in the reader's time. */
  daily: string;
}

const COLUMN = "w-24 text-center";

function AsTable({ all, groups, daily }: Shown) {
  return (
    <Table className="table-fixed">
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Notification</TableHead>
          {MODES.map((m) => (
            <TableHead key={m.value} scope="col" className={`${COLUMN} whitespace-normal`}>
              {m.label}
              {m.value === "daily" && daily && <span className="block text-xs font-normal text-muted-foreground">at {daily}</span>}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        <TableLine line={all} />
        {groups.map((g) => [
          <TableRow key={g.title} className="bg-muted hover:bg-muted"><TableHead scope="colgroup" colSpan={4} className="h-auto py-1.5 text-foreground">{g.title}</TableHead></TableRow>,
          ...g.lines.map((l) => <TableLine key={l.row} line={l} />),
        ])}
        <TableRow>
          <TableHead scope="row" className="h-auto py-2 font-normal whitespace-normal text-foreground"><Words name="Account" what={ACCOUNT_KIND} /></TableHead>
          <TableCell colSpan={3} className="text-center text-muted-foreground">Always immediately</TableCell>
        </TableRow>
      </TableBody>
    </Table>
  );
}

function Words({ name, what, save }: { name: string; what: string; save?: Save }) {
  return (
    <span className="grid min-w-0 wrap-anywhere">
      <span className="font-semibold">{name}</span>
      {what && <span className="text-xs text-muted-foreground">{what}</span>}
      <SaveNote save={save} />
    </span>
  );
}

function TableLine({ line: l }: { line: Line }) {
  return (
    <TableRow>
      <TableHead scope="row" className="h-auto py-2 font-normal whitespace-normal text-foreground"><Words name={l.name} what={l.what} save={l.save} /></TableHead>
      {MODES.map((m) => (
        <TableCell key={m.value} className="p-0 text-center">
          <RadioMark name={`emails-${l.row}`} label={`${l.name}: ${m.label}`} checked={l.mode === m.value} disabled={l.off} onChoose={() => l.onChoose(m.value)} />
        </TableCell>
      ))}
    </TableRow>
  );
}

function AsList({ all, groups, daily }: Shown) {
  return (
    <>
      {daily && <p className="text-xs text-muted-foreground">The daily summary is sent at {daily}.</p>}
      <ul className="grid">
        <ListLine line={all} />
        {groups.map((g) => [
          <li key={g.title} className="border-b bg-muted px-2 py-1.5 font-semibold">{g.title}</li>,
          ...g.lines.map((l) => <ListLine key={l.row} line={l} />),
        ])}
        <li className="grid gap-1 py-2.5"><Words name="Account" what={ACCOUNT_KIND} /><span className="text-xs text-muted-foreground">Always immediately</span></li>
      </ul>
    </>
  );
}

function ListLine({ line: l }: { line: Line }) {
  return (
    <li className="flex items-start justify-between gap-3 border-b py-2.5">
      <Words name={l.name} what={l.what} save={l.save} />
      <Select value={l.mode ?? ""} disabled={l.off} onValueChange={(v) => l.onChoose(v as NotificationMode)}>
        <SelectTrigger aria-label={l.name} className="w-38 shrink-0"><SelectValue placeholder="Mixed" /></SelectTrigger>
        <SelectContent>{MODES.map((m) => <SelectItem key={m.value} value={m.value}>{m.label}</SelectItem>)}</SelectContent>
      </Select>
    </li>
  );
}
