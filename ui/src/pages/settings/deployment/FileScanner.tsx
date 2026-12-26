import { useMemo } from "react";

import { useScannerTest } from "@/api/admin/hooks/scannerTest";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { DurationField, SizeField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { TextField } from "@/components/ui/text-field";
import { saySaveFailed } from "@/lib/detail";
import { Opens } from "../section/go";
import { toAutomation } from "../section/places";
import { Said } from "../section/Said";
import { Beside, Lines, Section } from "../section/Section";
import { Shortened } from "../section/Shortened";
import { useSection } from "../section/useSection";
import { addressProblem, PLAN, risksOf, tidyAddress, type ScannerForm, type ScannerSettings, type ScannerUse } from "./scanner";

const MB = 1024 ** 2;
const TIMES = ["s", "m"] as ("s" | "m")[];
const SIZES = ["MB", "GB"] as ("MB" | "GB")[];
const NO_USES: ScannerUse[] = [];

const Code = ({ children }: { children: string }) => <code className="font-mono text-code wrap-anywhere">{children}</code>;

export function FileScanner() {
  const test = useScannerTest();
  const silent = test.data?.answers === false ? test.variables?.address : undefined;
  const plan = useMemo(() => ({ ...PLAN, risks: (was: ScannerForm, now: ScannerForm, uses: ScannerUse[] | undefined) => risksOf(was, now, uses?.length ?? 0, silent) }), [silent]);
  const s = useSection(plan);
  return (
    <Section
      of={s}
      title="File scanner"
      about="Checks files for viruses before a form, message or automation takes them."
      side={
        <>
          <Now settings={s.view?.settings} onAgain={s.onAgain} />
          <Beside title="Scan files with it" failed={s.factsFailed}><Uses uses={s.facts ?? NO_USES} /></Beside>
        </>
      }
    >
      {(form) => (
        <SettingsGroup>
          <Setting {...s.setting("enabled")} wide>
            <SwitchField {...s.on("enabled")} help="You need a ClamAV server in your own network. The portal has none of its own." />
          </Setting>
          {form.enabled && (
            <>
              <Setting {...s.setting("address")} wide>
                <div onBlur={() => { if (tidyAddress(form.address) !== form.address) s.set({ address: tidyAddress(form.address) }); }}>
                  <TextField {...s.on("address")} required missing="Type the address." max={255} example="clamd:3310" check={addressProblem} help="Its name and port. Nobody signs in there, so only this portal should be able to reach it." />
                </div>
                <TryIt test={test} form={form} />
              </Setting>
              <Setting {...s.setting("timeout_seconds")}>
                <DurationField {...s.on("timeout_seconds")} required units={TIMES} min={1} max={60} example="15 seconds" help="From 1 second to 1 minute, for each file, sending it included. Larger files need longer. If there is no answer by then, the file is refused." />
              </Setting>
              <Setting {...s.setting("max_bytes")}>
                <SizeField {...s.on("max_bytes")} required units={SIZES} min={MB} max={2048 * MB} example="25 MB" help="Up to 2 GB. A larger file is refused." />
                <p className="text-xs text-muted-foreground">
                  ClamAV has limits of its own, in its file <Code>clamd.conf</Code>: <Code>StreamMaxLength</Code>, <Code>MaxFileSize</Code> and <Code>MaxScanSize</Code>. Set them at least as high. Also set <Code>AlertExceedsMax yes</Code> there. Without it, ClamAV answers “clean” although it did not read all of a file. Set <Code>AlertEncrypted yes</Code> too, or it answers “clean” for a file with a password.
                </p>
              </Setting>
            </>
          )}
        </SettingsGroup>
      )}
    </Section>
  );
}

const USUAL_WAIT = 15;

/** Whether a scanner answers at the address in the box, before it is saved. */
function TryIt({ test, form }: { test: ReturnType<typeof useScannerTest>; form: ScannerForm }) {
  const address = tidyAddress(form.address);
  const same = test.variables?.address === address;
  return (
    <div className="grid justify-items-start gap-1">
      <Button type="button" variant="outline" reason={addressProblem(address) ? "Type the address first" : undefined} busy={test.isPending && "Asking the scanner…"} onClick={() => test.mutate({ address, seconds: form.timeout_seconds || USUAL_WAIT })}>Test this address</Button>
      <div role="status">{same && <TrySaid test={test} />}</div>
    </div>
  );
}

function TrySaid({ test: { data, error } }: { test: ReturnType<typeof useScannerTest> }) {
  if (error) return <Said>It could not be asked. {saySaveFailed(error)}</Said>;
  if (!data) return null;
  if (data.answers) return <Said ok>It answers.</Said>;
  return <><Said>It does not answer.</Said><p className="text-xs text-muted-foreground wrap-anywhere">{data.reason}</p></>;
}

/** Whether the saved scanner answers, and what happens to files meanwhile. */
function Now({ settings, onAgain }: { settings: ScannerSettings | undefined; onAgain: () => void }) {
  if (!settings) return null;
  const on = settings.status === "answering" || settings.status === "unreachable";
  return (
    <Beside title="Now">
      {!on && <p>Files are not scanned. Forms and messages take them unchecked. Automations that scan a file get no result, and may refuse it.</p>}
      {on && (
        <>
          <div role="status">
            {settings.status === "answering" ? <Said ok>The scanner answers.</Said> : <><p><Said>The scanner does not answer.</Said> Forms that scan files are refusing them.</p><p className="mt-1 text-xs text-muted-foreground wrap-anywhere">{settings.status_message}</p></>}
          </div>
          <p className="text-xs text-muted-foreground wrap-anywhere">{settings.address}</p>
          <div><Button type="button" variant="outline" onClick={onAgain}>Check again</Button></div>
        </>
      )}
    </Beside>
  );
}

function Uses({ uses }: { uses: ScannerUse[] }) {
  if (uses.length === 0) return <p>No form or automation scans files yet. In a form, scanning is chosen for each file field.</p>;
  return (
    <Shortened items={uses} first={5}>
      {(shown) => <Lines lines={shown.map((u) => ({ id: u.id, title: <Opens to={toAutomation(u.id)}>{u.name}</Opens>, text: u.kind === "form" ? "Form" : "Automation" }))} />}
    </Shortened>
  );
}
