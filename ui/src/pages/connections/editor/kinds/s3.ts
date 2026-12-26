import type { PickItem } from "@/lib/picker";
import { Globe } from "lucide-react";
import { wrongAddress } from "../auth/checks";

const AMERICA = "America";
const EUROPE = "Europe";
const ASIA = "Asia and Pacific";
const AFRICA = "Africa and Middle East";

const PLACES: [string, string, string][] = [
  ["us-east-1", "N. Virginia", AMERICA], ["us-east-2", "Ohio", AMERICA], ["us-west-1", "N. California", AMERICA], ["us-west-2", "Oregon", AMERICA], ["ca-central-1", "Canada", AMERICA], ["sa-east-1", "São Paulo", AMERICA],
  ["eu-central-1", "Frankfurt", EUROPE], ["eu-west-1", "Ireland", EUROPE], ["eu-west-2", "London", EUROPE], ["eu-west-3", "Paris", EUROPE], ["eu-north-1", "Stockholm", EUROPE], ["eu-south-1", "Milan", EUROPE],
  ["ap-southeast-1", "Singapore", ASIA], ["ap-southeast-2", "Sydney", ASIA], ["ap-northeast-1", "Tokyo", ASIA], ["ap-northeast-2", "Seoul", ASIA], ["ap-south-1", "Mumbai", ASIA],
  ["af-south-1", "Cape Town", AFRICA], ["me-south-1", "Bahrain", AFRICA],
];

export const REGIONS: PickItem[] = PLACES.map(([id, detail, group]) => ({ id, name: id, detail, group, icon: Globe }));

/** Amazon opens new regions, so one that is not in the list can be typed. */
export const typedRegion = (text: string): PickItem | null => (/^[a-z]{2}(-[a-z]+)+-\d$/.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "Typed", icon: Globe } : null);

const HAS_BUCKET = "This address has the name of a bucket in it. Take it out. The buckets are found by themselves.";

/** The address of a store, without the name of a bucket. */
export function wrongStore(address: string): string {
  const text = address.trim();
  const inside = /^https?:\/\/s3[.-][^/]*amazonaws\.com\/[^/?#]/i.test(text) || /^https?:\/\/[^./]+\.s3[.-][^/]*amazonaws\.com/i.test(text);
  return wrongAddress(address, "as the access keys below") || (inside ? HAS_BUCKET : "");
}

/** A path after the host may be a bucket: only the person can tell. */
export const mayNameBucket = (address: string): boolean => wrongStore(address) === "" && /^https?:\/\/[^/]+\/[^/?#]/i.test(address.trim());

export const wrongPrefix = (text: string): string => (/^[a-z0-9.-]*$/.test(text) ? "" : "Names of buckets have only small letters, numbers, dots and dashes.");
