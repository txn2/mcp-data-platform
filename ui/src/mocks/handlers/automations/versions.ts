import { http, HttpResponse } from "msw";

import { saveSource } from "../../data/automations/code";
import { comparedGraph, graphOf, libraryOf } from "../../data/automations/graph";
import { flowOfRun } from "../../data/automations/runFlow";
import { runs } from "../../data/automations/store";
import { historyOf, record, rowsOf, versionOf } from "../../data/automations/versions";
import { mockList } from "../../serverList";
import { changedFirst, forOne, forOwner } from "./one";
import { differs, gone, PORTAL, problem } from "./shared";

// Every saved version, and going back to one (#3418). The steps of each, and of a run (#3408).

export const versionHandlers = [
  http.get(`${PORTAL}/scripts/:id/versions/list`, forOne((a, request) => mockList(request, rowsOf(a), {
    text: (v) => [`version ${v.version}`, String(v.version), v.change_summary, v.saved_by, v.saved_at.slice(0, 10)],
    id: (v) => String(v.version),
  }))),
  http.get(`${PORTAL}/scripts/:id/versions/:version/graph`, forOne((a, request, { version }) => {
    const all = historyOf(a);
    const source = all.find((v) => v.version === Number(version))?.source;
    if (source === undefined) return gone();
    const other = Number(new URL(request.url).searchParams.get("compare"));
    const before = all.find((v) => v.version === other)?.source;
    const graph = graphOf(source);
    const shown = before === undefined ? graph : comparedGraph(graphOf(before), graph, before, source);
    return HttpResponse.json({ script_id: a.id, version: Number(version), ...shown, ...(before !== undefined && { compared_with: other }), ...(a.library && { library: libraryOf(source, a.code, Number(version)) }) });
  })),
  http.get(`${PORTAL}/scripts/:id/runs/:run/flow`, forOwner((a, _request, { run }) => {
    const it = runs.find((r) => r.id === run && r.automation.id === a.id);
    return it ? HttpResponse.json(flowOfRun(it, historyOf(a).find((v) => v.version === it.version)?.source ?? "")) : gone();
  })),
  http.get(`${PORTAL}/scripts/:id/versions/:version`, forOne((a, request, { version }) => {
    const other = new URL(request.url).searchParams.get("with");
    const one = versionOf(a, Number(version), other === null ? undefined : Number(other));
    return one ? HttpResponse.json(one) : gone();
  })),
  http.post(`${PORTAL}/scripts/:id/versions/:version/restore`, forOwner(async (a, request, { version }) => {
    const first = changedFirst(a, request);
    if (first) return first;
    const back = historyOf(a).find((v) => v.version === Number(version));
    if (!back) return problem(404, "This version does not exist.");
    const { change_summary: summary, user_agreed: agreed } = (await request.json()) as { change_summary?: string; user_agreed?: boolean };
    if (a.id === "script-001" && !agreed) return differs();
    if (back.source !== historyOf(a)[0]!.source) {
      saveSource(a, back.source);
      record(a, ["code"], { source: back.source, params: back.params, change_summary: summary || `It is version ${version} again.` });
    }
    return HttpResponse.json({ applied: true, version: a.version, message: "Saved, and this version is what runs now." });
  })),
];
