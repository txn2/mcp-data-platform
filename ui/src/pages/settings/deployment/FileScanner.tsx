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
      title="Virus scanner"
      about="Scans files for viruses before a form, message or automation accepts them."
      side={
        <>
          <Now settings={s.view?.settings} onAgain={s.onAgain} />
          <Beside title="Scan uploaded files" failed={s.factsFailed}><Uses uses={s.facts ?? NO_USES} /></Beside>
        </>
      }
    >
      {(form) => (
        <SettingsGroup>
          <Setting {...s.setting("enabled")} wide>
            <SwitchField {...s.on("enabled")} help="Requires a ClamAV server in your own network." />
          </Setting>
          {form.enabled && (
            <>
              <Setting {...s.setting("address")} wide>
                <div onBlur={() => { if (tidyAddress(form.address) !== form.address) s.set({ address: tidyAddress(form.address) }); }}>
                  <TextField {...s.on("address")} required missing="Enter the server address." max={255} example="clamd:3310" check={addressProblem} help="Host name and port. ClamAV has no sign-in, so make sure that only this portal can reach it." />
                </div>
                <TryIt test={test} form={form} />
              </Setting>
              <Setting {...s.setting("timeout_seconds")}>
                <DurationField {...s.on("timeout_seconds")} required units={TIMES} min={1} max={60} example="15 seconds" help="From 1 second to 1 minute per file, including the upload to the scanner. If there is no result in time, the file is rejected." />
              </Setting>
              <Setting {...s.setting("max_bytes")}>
                <SizeField {...s.on("max_bytes")} required units={SIZES} min={MB} max={2048 * MB} example="25 MB" help="Up to 2 GB. Larger files are rejected." />
                <p className="text-xs text-muted-foreground">
                  ClamAV has its own limits in <Code>clamd.conf</Code>: <Code>StreamMaxLength</Code>, <Code>MaxFileSize</Code> and <Code>MaxScanSize</Code>. Set them to at least the same size. Also set <Code>AlertExceedsMax yes</Code> there, or ClamAV reports files over its limits as clean. Set <Code>AlertEncrypted yes</Code> too, or it reports password-protected files as clean.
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
      <Button type="button" variant="outline" reason={addressProblem(address) ? "Enter the address first" : undefined} busy={test.isPending && "Checking…"} onClick={() => test.mutate({ address, seconds: form.timeout_seconds || USUAL_WAIT })}>Check connection</Button>
      <div role="status">{same && <TrySaid test={test} />}</div>
    </div>
  );
}

function TrySaid({ test: { data, error } }: { test: ReturnType<typeof useScannerTest> }) {
  if (error) return <Said>The check failed. {saySaveFailed(error)}</Said>;
  if (!data) return null;
  if (data.answers) return <Said ok>Connected.</Said>;
  return <><Said>No response.</Said><p className="text-xs text-muted-foreground wrap-anywhere">{data.reason}</p></>;
}

/** Whether the saved scanner answers, and what happens to files meanwhile. */
function Now({ settings, onAgain }: { settings: ScannerSettings | undefined; onAgain: () => void }) {
  if (!settings) return null;
  const on = settings.status === "answering" || settings.status === "unreachable";
  return (
    <Beside title="Status">
      {!on && <p>Files are not scanned. Forms and messages accept them unchecked. Automations that scan files get no result and may reject the files.</p>}
      {on && (
        <>
          <div role="status">
            {settings.status === "answering" ? <Said ok>The scanner is working.</Said> : <><p><Said>The scanner does not respond.</Said> Forms that scan files are rejecting uploads.</p><p className="mt-1 text-xs text-muted-foreground wrap-anywhere">{settings.status_message}</p></>}
          </div>
          <p className="text-xs text-muted-foreground wrap-anywhere">{settings.address}</p>
          <div><Button type="button" variant="outline" onClick={onAgain}>Check again</Button></div>
        </>
      )}
    </Beside>
  );
}

function Uses({ uses }: { uses: ScannerUse[] }) {
  if (uses.length === 0) return <p>No forms or automations scan files yet. In a form, you can turn on scanning for each file field.</p>;
  return (
    <Shortened items={uses} first={5}>
      {(shown) => <Lines lines={shown.map((u) => ({ id: u.id, title: <Opens to={toAutomation(u.id)}>{u.name}</Opens>, text: u.kind === "form" ? "Form" : "Automation" }))} />}
    </Shortened>
  );
}
