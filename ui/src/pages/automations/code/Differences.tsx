import type { Difference } from "@/api/automations/code";
import { Few } from "../parts/Few";

const FIRST = 6;

/** What new code does differently, found by running it with the data of earlier runs. */
export function Differences({ list }: { list: Difference[] }) {
  return (
    <Few items={list} most={FIRST}>
      {(shown) => <ul className="list-disc pl-5 wrap-anywhere">{shown.map((d, i) => <li key={`${d.run}:${d.subject}:${i}`}>{sayDifference(d)}</li>)}</ul>}
    </Few>
  );
}

/** Only the first letter is changed: the rest is the text of the server. */
export const sayDifference = ({ subject, detail }: Difference) => {
  const text = detail || subject;
  return /^(returns|writes|sends|reads|calls)\b/.test(text) ? `It ${text}` : text.charAt(0).toUpperCase() + text.slice(1);
};
