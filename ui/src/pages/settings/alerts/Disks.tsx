import { useMutation } from "@tanstack/react-query";

import { saveSetting } from "@/api/admin/hooks/settingSections";
import { Button } from "@/components/ui/button";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { TextField } from "@/components/ui/text-field";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import type { SettingOf } from "../section/Levels";
import { Said } from "../section/Said";
import { Texts } from "../section/Texts";

/** Where the disks of the file storage are read. */
export interface Cluster {
  master_url: string;
  volume_urls: string[];
}

interface DisksAnswer {
  answers: boolean;
  free_bytes?: number;
  servers?: number;
  unreached?: string[];
}

const useCheckDisks = () => useMutation({ mutationFn: (cluster: Cluster) => saveSetting<DisksAnswer>("/settings/storage/check-disks", cluster, undefined, "POST") });

const WHOLE = /^https?:\/\/[^\s/]+(:\d+)?\/?$/;
const masterProblem = (v: string) => (v.trim() && !WHOLE.test(v.trim()) ? "Enter the full address, such as http://seaweedfs-master:9333." : "");
const volumeProblem = (v: string) => (WHOLE.test(v) ? "" : "Enter the full address, such as http://seaweedfs-volume-1:8080.");

interface FieldOf<V> {
  label: string;
  value: V;
  onChange: (value: V) => void;
}

/** The disks behind the buckets, for a platform that keeps its files in SeaweedFS. */
export function Disks({ master, volumes, setting }: { master: FieldOf<string>; volumes: FieldOf<string[]>; setting: (name: "master_url" | "volume_urls") => SettingOf }) {
  return (
    <SettingsGroup title="File storage disks" about="Files are stored in SeaweedFS. The free disk space is read from its master server.">
      <Setting {...setting("master_url")} wide>
        <TextField
          {...master}
          required={volumes.value.length > 0}
          missing="Enter the master address to use volume servers."
          max={255}
          example="http://seaweedfs-master:9333"
          check={masterProblem}
          help="Leave empty if you do not want to monitor the disks."
        />
        <Check cluster={{ master_url: master.value.trim(), volume_urls: volumes.value }} />
      </Setting>
      <Setting {...setting("volume_urls")} wide>
        <Texts
          {...volumes}
          one="address"
          many="addresses"
          max={32}
          placeholder="http://seaweedfs-volume-1:8080"
          check={volumeProblem}
          help="Needed only if “Check connection” reports that a volume server cannot be reached. These addresses are then used instead."
        />
      </Setting>
    </SettingsGroup>
  );
}

function why(url: string) {
  if (!url) return "Enter the address first.";
  return masterProblem(url) || undefined;
}

function Check({ cluster }: { cluster: Cluster }) {
  const check = useCheckDisks();
  const tried = check.variables;
  // An answer is about the addresses it was asked for.
  const mine = tried?.master_url === cluster.master_url && tried.volume_urls.join() === cluster.volume_urls.join();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" busy={check.isPending && "Checking…"} reason={why(cluster.master_url)} onClick={() => check.mutate(cluster)}>Check connection</Button>
      <span role="status">{mine && <Answer answer={check.data} failed={check.error} />}</span>
    </div>
  );
}

function Answer({ answer, failed }: { answer?: DisksAnswer; failed: Error | null }) {
  if (failed) return <Said>{failed.message}</Said>;
  if (!answer) return null;
  if (!answer.answers) return <Said>No response. Check the address, and that the platform can reach it.</Said>;
  const missed = answer.unreached ?? [];
  return (
    <Said ok={missed.length === 0}>
      Connected. {plural(answer.servers ?? 0, "server")}, {formatBytes(answer.free_bytes ?? 0)} free.
      {missed.length > 0 && ` Not reachable: ${missed.join(", ")}.`}
    </Said>
  );
}
