import { useState } from "react";

import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { secretAt, textOf } from "../config";
import { useEditor } from "../context";
import { Group, LengthOf, SizeOf, TextOf, YesOf } from "../fields";
import { SecretOf } from "../SecretOf";
import { mayNameBucket, REGIONS, typedRegion, wrongPrefix, wrongStore } from "./s3";

const MB = 1024 ** 2;

function Where() {
  const { config, set } = useEditor();
  const [amazon, setAmazon] = useState(!("endpoint" in config));
  const region = textOf(config, "region");
  const choose = (where: string) => {
    setAmazon(where === "amazon");
    // Most stores other than Amazon have the bucket in the path.
    set(where === "amazon" ? { endpoint: undefined, region: undefined, use_path_style: undefined } : { region: undefined, use_path_style: true });
  };
  return (
    <Group title="Storage service">
      <RadioField
        label="Provider" value={amazon ? "amazon" : "other"} onChange={choose}
        options={[{ value: "amazon", label: "Amazon S3" }, { value: "other", label: "Other S3-compatible service", help: "Requires the endpoint URL." }]}
      />
      {amazon ? (
        <PickOneField
          label="Region" required={!("profile" in config)} missing="Choose the region of the buckets." help="Shown next to the bucket name in the AWS console." value={region || null} onChange={(v) => set({ region: v })} known={region ? [REGIONS.find((r) => r.id === region) ?? { id: region, name: region }] : []}
          source={{ word: ["region", "regions"], placeholder: "Search, for example Frankfurt", items: REGIONS, accept: typedRegion, hint: "Or enter one, such as us-east-1" }}
        />
      ) : (
        <>
          <TextOf k="endpoint" label="URL" required max={300} missing="Enter the URL of the service, such as https://files.example.com." help="Without the bucket name." check={wrongStore} />
          {mayNameBucket(textOf(config, "endpoint")) && <Note>If the last part of this URL is a bucket name, remove it. Buckets are found automatically.</Note>}
          <TextOf k="region" label="Region" max={60} help="Most S3-compatible services accept any value. Default: us-east-1." />
        </>
      )}
    </Group>
  );
}

const KEYS = ["access_key_id", "secret_access_key", "session_token"];

function Keys() {
  const { config, set } = useEditor();
  const [id, key] = [textOf(config, "access_key_id").trim() !== "", secretAt(config, "secret_access_key") !== ""];
  const [out, setOut] = useState(0);
  const takeOut = () => {
    const was = Object.fromEntries(KEYS.map((k) => [k, config[k]]));
    set(Object.fromEntries(KEYS.map((k) => [k, undefined])));
    setOut(out + 1);
    toast({ text: "Both keys were removed. They are deleted when you save.", undo: () => set(was) });
  };
  return (
    <Group title="Sign-in">
      <TextOf k="access_key_id" label="Access key ID" max={200} code required={key} missing="Enter the access key ID for this secret key, or remove both keys." help="Leave both keys empty if the server of the portal already has access." />
      <SecretOf key={out} k="secret_access_key" label="Secret access key" required={id} missing="Enter both keys, or leave both empty." />
      {"session_token" in config && <SecretOf k="session_token" label="Session token" help="Required only for temporary keys." out="Remove session token" />}
      {(id || key) && <Button type="button" variant="link" className="justify-self-start px-0" onClick={takeOut}>Remove both keys</Button>}
    </Group>
  );
}

const SHOWN = 8;

/** Which buckets the start of the name leaves, from the last check. */
function Buckets({ start }: { start: string }) {
  const { names } = useEditor();
  if (names?.error) return <Note tone="warn">The buckets could not be loaded, so matching buckets cannot be shown.</Note>;
  if (!names) return <p className="text-xs text-muted-foreground">Select “Test connection” to list the buckets here.</p>;
  return <Fitting start={start} all={names.buckets ?? []} />;
}

function sayFitting(start: string, fit: number, all: number): string {
  if (start) return `${plural(fit, "bucket")} of ${sayCount(all)} available`;
  return all === 1 ? "1 bucket available" : `All ${sayCount(all)} buckets available`;
}

function Fitting({ start, all }: { start: string; all: string[] }) {
  if (all.length === 0) return <p>No buckets are available with these keys.</p>;
  const fit = all.filter((b) => b.startsWith(start));
  if (fit.length === 0) return <Note tone="warn" title={`No bucket starts with “${start}”.`}>You can save the connection, but it would show no files.</Note>;
  return (
    <div role="status">
      <p className="font-semibold">{sayFitting(start, fit.length, all.length)}</p>
      <ul className="mt-1 grid gap-0.5">
        {fit.slice(0, SHOWN).map((b) => <li key={b}><code className="font-mono text-code wrap-anywhere">{start && <b>{start}</b>}{b.slice(start.length)}</code></li>)}
      </ul>
      {fit.length > SHOWN && <p className="text-xs text-muted-foreground">and {sayCount(fit.length - SHOWN)} more</p>}
    </div>
  );
}

/** The settings of a store of files (#3473). */
export function S3Fields() {
  const { config } = useEditor();
  const start = textOf(config, "bucket_prefix").trim();
  return (
    <>
      <Where />
      <Keys />
      <Group title="Permissions">
        <TextOf k="bucket_prefix" label="Bucket prefix" max={63} code help="Only buckets whose names start with this text are available. Leave empty for all buckets." check={wrongPrefix} />
        {wrongPrefix(start) === "" && <Buckets start={start} />}
        <YesOf k="read_only" label="Read-only" help="Files cannot be added, changed or deleted by anyone." />
        <FormFold label="More settings">
          <YesOf k="use_path_style" label="Path-style URLs" help="Required by most services other than Amazon S3. Turn this on if the service reports that a bucket does not exist." />
          <SizeOf k="max_get_size" label="Maximum download size" units={["MB", "GB"]} min={MB} max={1024 ** 4} example="10 MB" help="Default: 10 MB. Larger files are rejected." />
          <SizeOf k="max_put_size" label="Maximum upload size" units={["MB", "GB"]} min={MB} max={1024 ** 4} example="100 MB" help="Default: 100 MB." />
          <LengthOf k="timeout" label="Timeout" units={["s", "m"]} min={1} max={3600} example="30 seconds" help="Default: 30 seconds." />
        </FormFold>
      </Group>
    </>
  );
}
