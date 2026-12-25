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
    <Group title="Where it is">
      <RadioField
        label="The files are at" value={amazon ? "amazon" : "other"} onChange={choose}
        options={[{ value: "amazon", label: "Amazon S3" }, { value: "other", label: "Another store that works like Amazon S3", help: "You need its address." }]}
      />
      {amazon ? (
        <PickOneField
          label="Region" required={!("profile" in config)} missing="Choose the region of the buckets." help="It stands beside the name of a bucket at Amazon." value={region || null} onChange={(v) => set({ region: v })} known={region ? [REGIONS.find((r) => r.id === region) ?? { id: region, name: region }] : []}
          source={{ word: ["region", "regions"], placeholder: "Search, for example Frankfurt", items: REGIONS, accept: typedRegion, hint: "Or type one, such as us-east-1" }}
        />
      ) : (
        <>
          <TextOf k="endpoint" label="Address" required max={300} missing="Type the address of the store, such as https://files.example.com." help="Without the name of a bucket." check={wrongStore} />
          {mayNameBucket(textOf(config, "endpoint")) && <Note>If the last part of this address is the name of a bucket, take it out. The buckets are found by themselves.</Note>}
          <TextOf k="region" label="Region" max={60} help="Most of these stores take any value. If empty, us-east-1." />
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
    toast({ text: "Both keys are taken out. They are gone after you save.", undo: () => set(was) });
  };
  return (
    <Group title="Sign-in">
      <TextOf k="access_key_id" label="Access key ID" max={200} code required={key} missing="Enter the access key ID that belongs to the secret key, or take both keys out." help="Leave both keys empty if the server of the portal has access already." />
      <SecretOf key={out} k="secret_access_key" label="Secret access key" required={id} missing="Enter both keys, or leave both empty." />
      {"session_token" in config && <SecretOf k="session_token" label="Session token" help="It belongs to keys that work for a short time." out="Take the session token out" />}
      {(id || key) && <Button type="button" variant="link" className="justify-self-start px-0" onClick={takeOut}>Take both keys out</Button>}
    </Group>
  );
}

const SHOWN = 8;

/** Which buckets the start of the name leaves, from the last check. */
function Buckets({ start }: { start: string }) {
  const { names } = useEditor();
  if (names?.error) return <Note tone="warn">The buckets could not be read, so it is not known which ones start this way.</Note>;
  if (!names) return <p className="text-xs text-muted-foreground">Press “Check”, and the buckets are listed here.</p>;
  return <Fitting start={start} all={names.buckets ?? []} />;
}

function sayFitting(start: string, fit: number, all: number): string {
  if (start) return `${plural(fit, "bucket")} of ${sayCount(all)} can be used`;
  return all === 1 ? "1 bucket can be used" : `All ${sayCount(all)} buckets can be used`;
}

function Fitting({ start, all }: { start: string; all: string[] }) {
  if (all.length === 0) return <p>There is no bucket yet that these keys can see.</p>;
  const fit = all.filter((b) => b.startsWith(start));
  if (fit.length === 0) return <Note tone="warn" title={`No bucket starts with “${start}”.`}>The connection could be saved, but it would show nothing.</Note>;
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
      <Group title="What is allowed">
        <TextOf k="bucket_prefix" label="Only buckets that start with" max={63} code help="Leave empty for all buckets. Others are not listed, and cannot be opened." check={wrongPrefix} />
        {wrongPrefix(start) === "" && <Buckets start={start} />}
        <YesOf k="read_only" label="Only reading" help="Files can be read. Adding, changing and deleting them is refused, for everybody." />
        <FormFold label="More settings">
          <YesOf k="use_path_style" label="The name of the bucket is part of the path" help="Most stores other than Amazon need it. Without it, they answer that a bucket does not exist." />
          <SizeOf k="max_get_size" label="Largest file that is read" units={["MB", "GB"]} min={MB} max={1024 ** 4} example="10 MB" help="If empty, 10 MB. Larger files are refused." />
          <SizeOf k="max_put_size" label="Largest file that is written" units={["MB", "GB"]} min={MB} max={1024 ** 4} example="100 MB" help="If empty, 100 MB." />
          <LengthOf k="timeout" label="Longest wait for an answer" units={["s", "m"]} min={1} max={3600} example="30 seconds" help="If empty, 30 seconds." />
        </FormFold>
      </Group>
    </>
  );
}
