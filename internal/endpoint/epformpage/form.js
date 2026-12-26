/*
 * A form the platform renders from the spec its endpoint answers (#2177, #2331,
 * #3534). It is served after fields.js, which draws the questions.
 *
 * The page reads its configuration from #form-config, fetches the form's spec
 * from /endpoints/{name}, passing on the query string it was opened with, so
 * form_spec(req) reads a link's token or id from req["query"], and posts the
 * submission back with the form token the spec came with. A viewer token, the
 * one the page was signed for from the browser's session or the one in the
 * form_viewer parameter, is sent as X-Form-Viewer; it and the embed marker are
 * never passed to the form. A bot check the endpoint names is answered with
 * /botcheck/solver.js. Framed, the page posts its height to its parent, which
 * the embed snippet sizes the frame by.
 *
 * What a person types is kept in the browser until it is sent, except files and
 * sensitive answers. Inside an asset a browser gives the page no storage, no
 * tabs and no printing, so nothing there offers them.
 */
(function () {
  "use strict";

  const { el, icon, field, bytes, count } = window.PlatformFormFields;
  const cfg = JSON.parse(document.getElementById("form-config").textContent);
  const app = document.getElementById("app");
  const root = document.documentElement;
  const params = new URLSearchParams(window.location.search);
  const viewer = cfg.viewer || params.get(cfg.viewer_param);
  const theme = params.get(cfg.theme_param);
  for (const own of [cfg.viewer_param, cfg.embed_param, cfg.theme_param]) params.delete(own);
  if (theme === "dark" || theme === "light") root.dataset.theme = theme;
  const framed = window.parent !== window;
  if (framed) root.classList.add("framed");
  const heading = framed ? "h2" : "h1";

  const store = (() => {
    try { const s = window.localStorage; s.setItem("form-test", "1"); s.removeItem("form-test"); return s; } catch { return null; }
  })();
  const query = params.toString();
  const keep = `form:${cfg.endpoint}:${cfg.person || ""}:${query}`;
  const KEPT_DAYS = 7;

  // state is the form on the page: its spec and token, its questions, and what
  // names this set of answers when it is sent.
  let state = null;

  // The height is posted to any parent: it says nothing but how tall the page
  // is, and the snippet checks the message came from this origin.
  function postHeight() {
    if (!framed) return;
    window.parent.postMessage({ type: cfg.height_message, endpoint: cfg.endpoint, height: Math.ceil(document.body.getBoundingClientRect().height) }, "*");
  }
  if (typeof ResizeObserver === "function") new ResizeObserver(postHeight).observe(document.body);
  window.addEventListener("load", postHeight);

  // ---- What the page says instead of the form.

  function show(node, one) {
    app.classList.toggle("one", Boolean(one));
    app.replaceChildren(node);
  }

  function title(text) { return el(heading, { tabindex: "-1", text }); }

  function button(label, act, primary) { return el("button", { type: "button", class: primary ? "btn primary" : "btn", text: label, onclick: act }); }

  function link(label, href, primary, tab) {
    return el("a", { class: primary ? "btn primary" : "btn", href, text: label, target: tab ? "_blank" : null, rel: tab ? "noopener" : null });
  }

  /** A card: a heading, sentences and what to do next. */
  function card(head, lines, actions, focus) {
    const h = title(head);
    show(el("section", { class: "card form-card" }, h, lines.map((l) => (typeof l === "string" ? el("p", { text: l }) : l)), actions.length > 0 ? el("div", { class: "actions" }, actions) : null), true);
    if (focus) h.focus();
  }

  const bold = (text) => el("b", { text });

  function signInCard() {
    const what = cfg.title || cfg.endpoint;
    card("Sign in to fill in this form", [
      el("p", null, bold(what), ` requires an account at ${cfg.site}.`),
      framed ? "Sign-in opens in a new tab, followed by the form." : "You will return to this form after signing in.",
    ], [link("Sign in", cfg.sign_in, true, framed)]);
  }

  function deniedCard() {
    card("You do not have access to this form", [
      cfg.account ? el("p", null, "You are signed in as ", bold(cfg.account), ". This account does not have access to the form.") : "This account does not have access to the form.",
      "Contact the person who sent you the link.",
    ], cfg.other_account ? [link("Use another account", cfg.other_account, false, framed)] : []);
  }

  function noLoad() {
    card("This form is temporarily unavailable", ["Something went wrong on our side.", "Try again in a few minutes."], [button("Try again", () => load(), true)]);
  }

  // ---- The preview, for the form's author.

  function segments(name, choices, act) {
    const group = el("div", { class: "seg", role: "group", "aria-label": name });
    choices.forEach(([value, label, on]) => group.append(el("button", { type: "button", text: label, "aria-pressed": String(on), onclick: (e) => {
      for (const b of group.children) b.setAttribute("aria-pressed", String(b === e.target));
      act(value);
    } })));
    return group;
  }

  function previewBar() {
    const dark = root.dataset.theme ? root.dataset.theme === "dark" : window.matchMedia("(prefers-color-scheme: dark)").matches;
    const width = segments("Preview size", [["wide", "Computer", true], ["phone", "Phone", false]], (v) => app.classList.toggle("phone", v === "phone"));
    width.classList.add("width");
    document.getElementById("preview").append(el("div", { class: "preview", role: "note" },
      cfg.automation ? el("a", { href: cfg.automation }, icon("back"), "Back to automation") : null,
      el("p", null, bold("Preview."), " Your code runs, but answers are not saved."),
      el("div", null, width, segments("Preview theme", [["light", "Light", !dark], ["dark", "Dark", dark]], (v) => { root.dataset.theme = v; }))));
  }

  // ---- The check for a person.

  function isChecked(method) {
    if (!cfg.bot_check) return false;
    const m = cfg.checked_methods || [];
    return m.length === 0 || m.includes(method) || (method === "HEAD" && m.includes("GET"));
  }

  // The answer to the check is made when the person begins, so that sending
  // does not wait for it. It is good for one request and for a short time, so
  // one older than CHECK_FRESH is made again.
  const CHECK_FRESH = 120000;
  const person = { line: el("div", { "aria-live": "polite" }), widget: el("div", { id: "check" }), answer: null, at: 0 };

  function say(kind) {
    const lines = {
      run: () => el("p", { class: "check-line" }, el("span", { class: "spin" }), "Running the bot check. This takes a few seconds"),
      ok: () => el("p", { class: "check-line" }, icon("check"), "Bot check passed"),
      failed: () => el("div", { class: "form-end" }, note("bad", el("p", null, bold("The bot check could not be completed."), " Your answers have been kept.")), el("div", { class: "actions" }, button("Try again", () => { check(true).catch(() => {}); }))),
    };
    person.line.replaceChildren(...(lines[kind] ? [lines[kind]()] : []));
  }

  function check(anew) {
    if (!anew && person.answer && Date.now() - person.at < CHECK_FRESH) return person.answer;
    say("run");
    person.at = Date.now();
    person.widget.replaceChildren();
    const box = el("div");
    person.widget.append(box);
    const mine = person.answer = window.PlatformBotCheck.answer(cfg.endpoint, { container: box }).then(
      (answer) => { if (person.answer === mine) { person.at = Date.now(); say("ok"); } return answer; },
      (e) => { if (person.answer === mine) { person.answer = null; say("failed"); } throw e; });
    return mine;
  }

  function spent() { person.answer = null; }

  function headers(method) {
    const h = {};
    if (viewer) h[cfg.viewer_header] = viewer;
    if (!isChecked(method)) return Promise.resolve(h);
    return check(false).then((answer) => { if (answer) h[window.PlatformBotCheck.header] = answer; return h; });
  }

  // ---- Showing the form.

  const readJSON = (r) => r.json().catch(() => ({})).then((body) => ({ status: r.status, ok: r.ok, body }));

  /** Fetches the form, and puts it on the page with the answers given, the name they are sent under and a word about them. */
  function load(answers, word, name) {
    return headers("GET")
      .then((h) => fetch(cfg.url + (query ? `?${query}` : ""), { headers: h, credentials: "omit" }))
      .then(readJSON)
      .then((res) => {
        if (isChecked("GET")) spent();
        if (res.status === 401 && cfg.sign_in) { signInCard(); return; }
        if (res.status === 401 || res.status === 403) { deniedCard(); return; }
        if (cfg.preview && !res.ok && typeof res.body.error === "string") { stopped(res.body.error); return; }
        if (!res.ok || !res.body.spec) { noLoad(); return; }
        render(res.body, answers, word, name);
      })
      .catch(noLoad);
  }

  /** The author's own code failed before there was a form. */
  function stopped(error) {
    card("Your code stopped with an error", ["This error is not shown to people who fill in the form.", el("pre", { class: "fault", tabindex: "0", role: "region", "aria-label": "Error in the code", text: error })], [button("Try again", () => load(), true)]);
  }

  function note(kind, ...content) { return el("div", { class: `note ${kind}`, role: kind === "bad" ? "alert" : "status" }, el("div", null, content)); }

  /** What is kept from the last time, null for nothing. */
  function kept() {
    if (!store || cfg.preview) return null;
    try {
      const saved = JSON.parse(store.getItem(keep));
      if (saved && Date.now() - saved.at < KEPT_DAYS * 864e5) return saved;
      store.removeItem(keep);
    } catch { /* what is there is not ours to read */ }
    return null;
  }

  function save() {
    if (!store || cfg.preview || !state) return;
    const values = {};
    for (const q of state.questions) if (!q.hidden && !q.f.sensitive && q.f.type !== "file" && !q.blank()) values[q.f.name] = q.get();
    try {
      if (Object.keys(values).length > 0) store.setItem(keep, JSON.stringify({ at: Date.now(), send: state.send, values }));
      else store.removeItem(keep);
    } catch { /* a full or closed store keeps nothing */ }
  }

  // The server tells changed answers from the ones that were sent before, so a set
  // of answers keeps its name until it has arrived or is cleared.
  function newSend() {
    const b = new Uint8Array(16);
    window.crypto.getRandomValues(b);
    return [...b].map((x) => x.toString(16).padStart(2, "0")).join("");
  }

  function render(answer, answers, word, sending) {
    const spec = answer.spec, prefill = spec.prefill || {}, saved = answers ? null : kept();
    const given = answers || (saved ? saved.values : {});
    state = { spec, token: answer.form_token, tokenField: answer.token_field, trapField: answer.honeypot_field, questions: [], send: sending || (saved && saved.send) || newSend(), busy: false, tried: false };
    const mine = state;
    const env = {
      limit: cfg.max_body, preview: cfg.preview, total: () => mine.questions.reduce((n, q) => n + (q.size ? q.size() : 0), 0),
      changed: () => {
        clear.hidden = false; dropUndo(); save(); summary(false);
        if (isChecked("POST") && !person.answer) check(false).catch(() => {});
      },
    };
    mine.questions = spec.fields.map((f) => {
      const q = field(f, prefill[f.name], env);
      if (!q.hidden && given[f.name] !== undefined) q.set(given[f.name]);
      return q;
    });
    const asked = mine.questions.filter((q) => !q.hidden), optional = asked.some((q) => !q.f.required);
    const name = spec.title || cfg.endpoint;
    if (!framed) document.title = cfg.site ? `${name} - ${cfg.site}` : name;
    const filled = !answers && (saved || asked.some((q) => prefill[q.f.name] !== undefined && !q.blank()));
    mine.top = el("div");
    mine.word = el("div");
    mine.trap = el("input", { type: "text", id: "f-trap", name: mine.trapField, tabindex: "-1", autocomplete: "off" });
    mine.sendButton = el("button", { type: "button", class: "btn primary", text: "Submit", onclick: submit });
    mine.bar = el("div", { class: "bar", role: "progressbar", "aria-label": "Sending", "aria-valuemin": "0", "aria-valuemax": "100", hidden: true }, el("i"));
    const clear = mine.clear = el("button", { type: "button", class: "text-btn", text: "Clear the form", hidden: Object.keys(given).length === 0, onclick: empty });
    const lines = [
      framed && cfg.site ? `Your answers go to ${cfg.site}.` : "", asked.length >= 30 ? `${asked.length} questions.` : "",
      optional ? "All questions are required unless marked as optional." : "", asked.some((q) => q.f.type === "checkbox" && !q.f.required) ? "Leave a checkbox empty to answer No." : "",
    ].filter(Boolean);
    // The page is sent from the button and from Enter in a one-line field, never
    // by a form element's own submission: inside an asset the page inherits the
    // asset's sandbox, which has no allow-forms.
    mine.body = el("div", { class: "ask", role: "form", "aria-label": name }, mine.questions.map((q) => q.node));
    mine.body.style.gap = "18px";
    mine.body.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.defaultPrevented && e.target.tagName === "INPUT" && !["checkbox", "radio", "file"].includes(e.target.type)) { e.preventDefault(); submit(); }
    });
    person.line.replaceChildren();
    show(el("section", { class: "card form-card" },
      el("div", { class: "form-head" }, title(name), spec.introduction ? el("p", { text: spec.introduction }) : null, lines.length > 0 ? el("p", { class: "quiet", text: lines.join(" ") }) : null),
      word === "old" ? note("", el("p", null, bold("The form was reloaded because it was open for more than a day."), " Your answers have been kept. Check them, then submit the form.")) : null,
      filled ? note("info", el("p", { text: "Some answers have been filled in for you. Please check them." })) : null,
      mine.top, mine.body,
      el("div", { class: "trap", "aria-hidden": "true" }, el("label", { for: "f-trap", text: "Leave this empty" }), mine.trap),
      el("div", { class: "form-end" },
        cfg.preview ? el("p", { class: "check-line" }, icon("shield"), "If the bot check is turned on, it appears here in the published form.") : [person.line, person.widget],
        mine.word, mine.bar, el("div", { class: "actions" }, mine.sendButton, clear),
        store && !cfg.preview ? el("p", { class: "quiet", text: "Your answers are saved in this browser until you submit the form. Files and sensitive answers are not saved." }) : null)));
    if (word || answers) app.querySelector(heading).focus();
  }

  // ---- Taking the answers out again, which can be undone.

  let undo = null;
  function dropUndo() { if (undo) { undo.remove(); undo = null; } }

  function empty() {
    const before = state.questions.map((q) => (q.hidden ? null : q.get())), sending = state.send;
    for (const q of state.questions) if (!q.hidden) q.set(q.f.type === "multiple_choice" || q.f.type === "file" ? [] : "");
    state.send = newSend(); state.tried = false; state.top.replaceChildren(); state.word.replaceChildren(); state.clear.hidden = true;
    save(); dropUndo();
    const mine = state;
    undo = el("div", { class: "undo", role: "status" }, el("span", { text: "Form cleared" }), button("Undo", () => {
      mine.questions.forEach((q, i) => { if (!q.hidden) q.set(before[i]); });
      mine.send = sending; mine.clear.hidden = false; save(); dropUndo(); app.querySelector(heading).focus();
    }));
    app.append(undo);
    app.querySelector(heading).focus();
  }

  // ---- Sending.

  /** The list of what needs a change, on top, once there are several. */
  function summary(all) {
    if (!state.tried) return;
    state.all = all || state.all;
    const bad = state.questions.filter((q) => q.node.querySelector && !q.hidden && !q.node.querySelector(".error").hidden);
    if (bad.length < 2) { state.top.replaceChildren(); return; }
    const FIRST = 6, shown = state.all ? bad : bad.slice(0, FIRST);
    state.top.replaceChildren(note("bad", bold(`${bad.length} answers need a change`), el("div", { class: "list" },
      shown.map((q) => el("button", { type: "button", class: "text-btn", text: q.label, onclick: () => q.focus() })),
      shown.length < bad.length ? el("button", { type: "button", class: "text-btn", text: `and ${bad.length - FIRST} more`, onclick: () => { summary(true); state.top.querySelectorAll(".list button")[FIRST].focus(); } }) : null)));
  }

  function mark(errors) {
    let first = null;
    for (const q of state.questions) {
      const text = errors(q);
      if (!q.hidden) { q.show(text || ""); if (text && !first) first = q; }
    }
    state.tried = true;
    summary(false);
    if (first) first.focus();
    return first;
  }

  function values() {
    const out = {};
    for (const q of state.questions) if (q.f.type !== "file") out[q.f.name] = q.get();
    out[state.tokenField] = state.token;
    out[state.trapField] = state.trap.value;
    return out;
  }

  /** The submission: JSON, or multipart/form-data when the form has a file question. */
  function body() {
    const plain = values();
    if (!state.questions.some((q) => q.f.type === "file")) return JSON.stringify(plain);
    const data = new FormData();
    for (const [name, v] of Object.entries(plain)) for (const item of Array.isArray(v) ? v : [v]) data.append(name, item);
    for (const q of state.questions) if (q.f.type === "file") for (const x of q.get()) data.append(q.f.name, x.file, x.file.name);
    return data;
  }

  // The endpoint is asked with XMLHttpRequest, which says how far a file is. It
  // sends the browser's cookies to its own origin, and the endpoint leaves them
  // out of a request that names a sending.
  function post(h, content, progress) {
    return new Promise((resolve, reject) => {
      const x = new XMLHttpRequest();
      x.open("POST", cfg.url);
      for (const [name, value] of Object.entries(h)) x.setRequestHeader(name, value);
      if (typeof content === "string") x.setRequestHeader("Content-Type", "application/json");
      x.setRequestHeader(cfg.send_header, state.send);
      x.upload.addEventListener("progress", (e) => { if (e.lengthComputable) progress(e.loaded, e.total); });
      x.addEventListener("load", () => {
        let answer = {};
        try { answer = JSON.parse(x.responseText); } catch { /* not the endpoint's own answer */ }
        resolve({ status: x.status, ok: x.status >= 200 && x.status < 300, body: answer });
      });
      for (const e of ["error", "abort", "timeout"]) x.addEventListener(e, () => reject(new Error(e)));
      x.send(content);
    });
  }

  const wait = (ms) => new Promise((resolve) => { setTimeout(resolve, ms); });

  /** Sends the answers, again while an earlier try is still being received, and
   * once more with a new answer to the check when that one was too old. */
  async function send(content, progress) {
    const again = () => headers("POST").then((h) => post(h, content, progress)).finally(spent);
    const ARRIVING = 15;
    let res = await again();
    for (let i = 0; i < ARRIVING && res.status === 409 && res.body.reason === "arriving"; i++) { await wait(2000); res = await again(); }
    if (res.status === 403 && isChecked("POST")) res = await again();
    return res;
  }

  function busy(on) {
    const total = state.questions.reduce((n, q) => n + (q.size ? q.size() : 0), 0);
    state.busy = on;
    state.body.inert = on;
    state.clear.hidden = on || state.questions.every((q) => q.hidden || q.blank());
    state.bar.hidden = !on || total === 0;
    if (on) { state.sendButton.setAttribute("aria-disabled", "true"); state.sendButton.replaceChildren(el("span", { class: "spin" }), "\u00a0Sending…"); } else { state.sendButton.removeAttribute("aria-disabled"); state.sendButton.textContent = "Submit"; }
    return (loaded, all) => {
      if (total === 0) return;
      const part = Math.min(1, loaded / all);
      state.bar.setAttribute("aria-valuenow", String(Math.round(part * 100)));
      state.bar.firstChild.style.width = `${part * 100}%`;
      state.sendButton.replaceChildren(el("span", { class: "spin" }), `\u00a0Sending, ${bytes(Math.round(total * part))} of ${bytes(total)}`);
    };
  }

  function submit() {
    if (state.busy) return;
    state.word.replaceChildren();
    for (const q of state.questions) q.tidy();
    if (mark((q) => q.check(true))) return;
    dropUndo();
    const progress = busy(true), mine = state;
    send(body(), progress)
      .then((res) => { busy(false); if (mine === state) answered(res); })
      .catch(() => { busy(false); if (!person.line.querySelector(".note")) { state.sendButton.textContent = "Try again"; tell("bad", "The connection was lost.", " We could not confirm that your answers were received. Try again. Duplicate submissions are counted once."); } });
  }

  function tell(kind, strong, rest) { state.word.replaceChildren(note(kind, el("p", null, bold(strong), rest))); state.sendButton.focus(); }

  const spell = (s) => (s >= 60 && s % 60 === 0 ? count(s / 60, "minute", "minutes") : count(s, "second", "seconds"));

  function answered(res) {
    if (res.ok) { sent(res.body); return; }
    if (res.status === 422) { refusedAnswers(res.body); return; }
    const reason = res.body.reason, why = {
      early: () => tell("", "The form was submitted too quickly.", ` Please wait ${spell(res.body.wait_seconds)}, then submit it again.`),
      hidden_field: () => { state.trap.value = ""; tell("", "Your browser filled in a hidden field.", " The field has been cleared. Submit the form again."); },
      too_old: () => again("old"), token: () => again("old"),
      arriving: () => tell("", "Your answers are still being processed.", " Keep this page open and submit the form again in a few minutes. Duplicate submissions are counted once."),
    }[reason];
    if (why) { why(); return; }
    if (res.status === 401 || res.status === 403) {
      // The page was open longer than its sign-in: what was typed is kept, and
      // opening it again brings it back.
      if (store && viewer) { save(); window.location.reload(); return; }
      deniedCard(); return;
    }
    if (res.status === 413) { tell("bad", "Your submission is too large.", ` The limit is ${bytes(cfg.max_body)}, including files.`); return; }
    if (cfg.preview && typeof res.body.error === "string") {
      state.word.replaceChildren(el("div", { class: "form-end" }, note("bad", el("p", null, bold("Your code stopped with an error."), " This error is not shown to people who fill in the form.")),
        el("pre", { class: "fault", tabindex: "0", role: "region", "aria-label": "Error in the code", text: res.body.error })));
      state.sendButton.focus(); return;
    }
    tell("bad", "Your answers could not be sent.", " Something went wrong on our side. Your answers have been kept. Try again later.");
  }

  /** Loads the form again with the answers it holds, files among them. */
  function again(word) {
    const answers = {};
    for (const q of state.questions) if (!q.hidden) answers[q.f.name] = q.get();
    load(answers, word, state.send);
  }

  function refusedAnswers(answer) {
    const errors = answer.errors || {}, files = answer.files || {}, known = new Set(state.questions.filter((q) => !q.hidden).map((q) => q.f.name));
    for (const q of state.questions) if (q.refuse && files[q.f.name]) q.refuse(files[q.f.name]);
    mark((q) => (typeof errors[q.f.name] === "string" ? errors[q.f.name] : ""));
    // An error the author's code names no question with is shown over the button.
    const rest = Object.entries(errors).filter(([name]) => !known.has(name)).map(([, text]) => String(text));
    if (rest.length > 0) { state.word.replaceChildren(note("bad", rest.map((text) => el("p", { text })))); if (rest.length === Object.keys(errors).length) state.sendButton.focus(); }
  }

  /** Where a form leads once it is accepted, "" for an address that is no page. */
  function onward(redirect) {
    if (!redirect) return "";
    try { const u = new URL(redirect, window.location.href); return ["http:", "https:"].includes(u.protocol) ? u.href : ""; } catch { return ""; }
  }

  function sent(answer) {
    if (store) { try { store.removeItem(keep); } catch { /* nothing was kept */ } }
    const next = onward(answer.redirect), anew = cfg.preview ? button("Try again", () => load({}), true) : button("Submit another response", () => load({}));
    if (next && cfg.preview) { card("Accepted", ["The published form would now open this page:", el("p", { class: "mono", text: next }), "Your answers were not saved."], [anew], true); return; }
    if (next) { window.location.assign(next); return; }
    const told = state.questions.filter((q) => !q.hidden && !q.f.sensitive);
    const details = el("details", { class: "sent" }, el("summary", { text: "Your answers" }), el("dl", null, told.flatMap((q) => [el("dt", { text: q.label }), el("dd", { text: q.text() })])));
    const h = title("Form submitted");
    show(el("section", { class: "card form-card" }, el("div", { class: "done" }, icon("done", 26, "ok-icon"), h),
      el("p", { class: "lines", text: answer.confirmation || "Thank you. We have received your answers." }),
      cfg.preview ? note("info", el("p", { text: "This was a preview. Your answers were not saved and no reference number was created." })) : answer.number ? el("p", null, "Your reference number is ", el("b", { class: "mono", text: answer.number }), ". Include it if you contact us about this form.") : null,
      told.length > 0 ? details : null,
      el("div", { class: "actions" }, store && !cfg.preview ? button("Print", () => { details.open = true; window.print(); }) : null, anew)));
    h.focus();
  }

  // ---- Where the page begins.

  if (cfg.preview && !cfg.refused) previewBar();
  if (cfg.refused === "not_yours") {
    card("This preview is not available to you", ["Only the person who created a preview can open it.", "Create your own from the page of the automation."], cfg.automation ? [link("Go to automation", cfg.automation, true)] : []);
  } else if (cfg.refused) deniedCard();
  else if (cfg.sign_in && !viewer) signInCard();
  else load();
})();
