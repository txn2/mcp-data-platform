/*
 * The questions of a form the platform renders (#3534): one object for each
 * field of the spec, with its element, its value, what is wrong with it and how
 * it reads. form.js puts them on the page. Every text comes from the form's
 * author or from the person, and is only ever set as text.
 */
(function () {
  "use strict";

  /** An element. A null, undefined or false attribute is left out. */
  const el = (tag, attrs, ...children) => {
    const node = document.createElement(tag);
    for (const [name, value] of Object.entries(attrs || {})) {
      if (name === "text") node.textContent = value;
      else if (name.startsWith("on")) node.addEventListener(name.slice(2), value);
      else if (value !== false && value !== null && value !== undefined) node.setAttribute(name, value === true ? "" : value);
    }
    node.append(...children.flat(Infinity).filter((c) => c !== null && c !== undefined && c !== ""));
    return node;
  };

  const ICONS = {
    x: "M18 6 6 18M6 6l12 12", check: "M20 6 9 17l-5-5", done: "M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0ZM8.5 12.5l2.5 2.5 5-5",
    search: "M21 21l-4.3-4.3M18 11a7 7 0 1 1-14 0 7 7 0 0 1 14 0Z", back: "M19 12H5M12 19l-7-7 7-7", shield: "M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10ZM9 12l2 2 4-4",
  };
  const icon = (name, size = 16, className = "") => {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    const attrs = { viewBox: "0 0 24 24", width: size, height: size, fill: "none", stroke: "currentColor", "stroke-width": 2, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true", class: className };
    for (const [k, v] of Object.entries(attrs)) svg.setAttribute(k, v);
    const path = document.createElementNS(ns, "path");
    path.setAttribute("d", ICONS[name]);
    svg.append(path);
    return svg;
  };

  const num = (n) => Number(n).toLocaleString("en-US", { maximumFractionDigits: 6 });
  const count = (n, one, many) => `${num(n)} ${n === 1 ? one : many}`;
  const bytes = (n) => {
    if (n < 1024) return `${n} B`;
    const units = ["KB", "MB", "GB"];
    let v = n / 1024, i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return `${Number(v.toFixed(1))} ${units[i]}`;
  };
  const length = (s) => [...s].length;
  const day = (v) => new Date(`${v}T12:00:00Z`).toLocaleDateString("en-US", { timeZone: "UTC", month: "long", day: "numeric", year: "numeric" });
  const list = (words) => (words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`);

  // How many choices are shown at once before they open as a list, and before
  // the list can be searched.
  const RADIOS = 6, BOXES = 12, SEARCHED = 20;
  const MAIL = /^[^\s@<>,;]+@[^\s@<>,;]+\.[^\s@<>,;]{2,}$/;

  // A message that appears while a button is being pressed moves the button away
  // from under the pointer, and the press is lost. So it waits for the release.
  let pressed = false, waiting = [];
  const release = () => { pressed = false; setTimeout(() => { const run = waiting; waiting = []; run.forEach((f) => f()); }, 0); };
  window.addEventListener("pointerdown", () => { pressed = true; }, true);
  for (const e of ["pointerup", "pointercancel"]) window.addEventListener(e, release, true);
  const settled = (f) => { if (pressed) waiting.push(f); else f(); };

  /** What a file field takes, in words. */
  function kinds(accept) {
    const named = {
      "image/*": "photos", "video/*": "videos", "audio/*": "sound recordings", "text/*": "text files", "application/pdf": "PDF files",
      "text/csv": "CSV files", "text/plain": "text files", "application/zip": "ZIP files", "application/msword": "Word documents",
      "application/vnd.openxmlformats-officedocument.wordprocessingml.document": "Word documents", "application/vnd.ms-excel": "Excel files",
      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": "Excel files",
      "application/vnd.openxmlformats-officedocument.presentationml.presentation": "PowerPoint files",
    };
    const pictures = accept.filter((a) => a.startsWith("image/") && a !== "image/*").map((a) => a.slice(6).replace(/\+xml$/, "").toUpperCase());
    const words = pictures.length > 0 && !accept.includes("image/*") ? [`${list(pictures)} pictures`] : [];
    for (const a of accept) {
      const word = named[a] || (a.startsWith("image/") ? "" : `${a.split("/")[1].replace(/^x-/, "")} files`);
      if (word && !words.includes(word)) words.push(word);
    }
    return words.length > 0 ? list(words) : "";
  }
  const capital = (s) => s.charAt(0).toUpperCase() + s.slice(1);

  /** What a required question that is empty asks for. */
  const MISSING = {
    number: "Enter a number.", date: "Select a date.", single_choice: "Select an option.", multiple_choice: "Select at least one option.",
    checkbox: "Select this box to submit the form.", file: "Select a file.", email: "Enter your email address.",
  };

  function range(f) {
    if (f.min === undefined && f.max === undefined) return "";
    if (f.min === undefined) return `${num(f.max)} or less.`;
    if (f.max === undefined) return `${num(f.min)} or more.`;
    return `${num(f.min)} to ${num(f.max)}.`;
  }

  /** 100,000 and 100 000 are one hundred thousand; 1,5 is one and a half. */
  function parse(text) {
    let x = text.trim();
    if (/^-?\d{1,3}([, ]\d{3})+(\.\d+)?$/.test(x)) x = x.replace(/[, ]/g, "");
    else if (/^-?\d+,\d+$/.test(x)) x = x.replace(",", ".");
    return /^-?(\d+\.?\d*|\.\d+)$/.test(x) ? Number(x) : NaN;
  }

  // Each control answers with its element, its value and the element that takes
  // the focus. changed is called when the person changes it.
  function textControl(f, id, value, changed) {
    const long = f.type === "long_text", number = f.type === "number";
    const input = el(long ? "textarea" : "input", {
      id, name: f.name, type: long ? null : { email: "email", date: "date" }[f.type] || "text", rows: long ? 4 : null,
      inputmode: number ? "decimal" : null, class: number ? "number" : null, autocomplete: f.sensitive ? "off" : f.type === "email" ? "email" : null,
      oninput: changed,
    });
    input.value = value === undefined || value === null ? "" : String(value);
    return {
      node: input, target: input, focus: () => input.focus(), get: () => input.value,
      set: (v) => { input.value = v || ""; },
      tidy: () => {
        if (long) return;
        let v = input.value.trim();
        if (number && !Number.isNaN(parse(v))) v = String(parse(v));
        if (f.type === "email") v = v.replace(/^.*<([^<>]+)>$/, "$1").replace(/^mailto:/i, "");
        if (v !== input.value && f.type !== "date") input.value = v;
      },
    };
  }

  function choiceControl(f, id, value, changed) {
    const many = f.type === "multiple_choice";
    const node = el("div", { id, class: many ? "options" : "options boxed" });
    const inputs = f.choices.map((c, i) => el("input", { type: many ? "checkbox" : "radio", id: `${id}-${i}`, name: f.name, value: c.value, onchange: changed }));
    f.choices.forEach((c, i) => node.append(el("label", { class: "option", for: `${id}-${i}` }, inputs[i], el("span", null, many ? c.label || c.value : el("b", { text: c.label || c.value })))));
    const set = (v) => { const on = (Array.isArray(v) ? v : [v]).map(String); inputs.forEach((i) => { i.checked = on.includes(i.value); }); };
    set(value === undefined || value === null ? [] : value);
    const chosen = () => inputs.filter((i) => i.checked).map((i) => i.value);
    return {
      node, target: node, set, focus: () => (inputs.find((i) => i.checked) || inputs[0]).focus(),
      get: () => (many ? chosen() : chosen()[0] || ""),
      // One choice that need not be made can be taken back, which a radio
      // button alone does not let anybody do.
      extra: many || f.required ? null : () => (chosen().length > 0 ? { text: "Clear selection", act: () => { set([]); inputs[0].focus(); } } : null),
    };
  }

  function selectControl(f, id, value, changed) {
    const select = el("select", { id, name: f.name, onchange: changed }, el("option", { value: "", text: "Select…" }), f.choices.map((c) => el("option", { value: c.value, text: c.label || c.value })));
    const set = (v) => { select.value = v === undefined || v === null ? "" : String(v); };
    set(value);
    return { node: select, target: select, get: () => select.value, set, focus: () => select.focus() };
  }

  /** A long list of choices: type to search it, one or several. */
  function searchControl(f, id, value, changed) {
    const many = f.type === "multiple_choice";
    const name = (v) => { const c = f.choices.find((x) => x.value === v); return c ? c.label || c.value : v; };
    let chosen = [], at = -1, shown = [];
    const chips = el("ul", { class: "chips", "aria-label": "Selected" });
    const input = el("input", {
      type: "text", id, role: "combobox", autocomplete: "off", spellcheck: "false", placeholder: many ? "Search and select" : "Search", "aria-expanded": "false",
      "aria-controls": `${id}-list`, "aria-autocomplete": "list",
    });
    const options = el("ul", { id: `${id}-list`, role: "listbox", hidden: true, "aria-label": f.label || f.name, "aria-multiselectable": many ? "true" : null });
    const close = () => { options.hidden = true; at = -1; input.setAttribute("aria-expanded", "false"); input.removeAttribute("aria-activedescendant"); if (!many) input.value = chosen.length > 0 ? name(chosen[0]) : ""; else input.value = ""; };
    const mark = () => {
      [...options.children].forEach((li, i) => li.classList.toggle("at", i === at));
      if (at >= 0) { input.setAttribute("aria-activedescendant", `${id}-o${at}`); options.children[at].scrollIntoView({ block: "nearest" }); }
      else input.removeAttribute("aria-activedescendant");
    };
    const draw = (all) => {
      const words = all ? "" : input.value.trim().toLowerCase();
      shown = f.choices.filter((c) => name(c.value).toLowerCase().includes(words));
      options.replaceChildren(...shown.map((c, i) => el("li", { id: `${id}-o${i}`, role: "option", "aria-selected": String(chosen.includes(c.value)), text: name(c.value), onpointerdown: (e) => { e.preventDefault(); pick(c.value); } })));
      if (shown.length === 0) options.append(el("li", { class: "none", role: "option", "aria-disabled": "true", "aria-selected": "false", text: "No results. Try another search term." }));
      options.hidden = false; input.setAttribute("aria-expanded", "true"); at = words && shown.length > 0 ? 0 : -1; mark();
    };
    const drawChips = () => {
      chips.hidden = !many || chosen.length === 0;
      chips.replaceChildren(...(many ? chosen : []).map((v) => el("li", null, el("span", { text: name(v) }), el("button", { type: "button", class: "icon-btn", "aria-label": `Remove ${name(v)}`, onclick: () => { chosen = chosen.filter((x) => x !== v); drawChips(); changed(); input.focus(); } }, icon("x", 14)))));
    };
    const pick = (v) => {
      if (!many) { chosen = [v]; close(); } else { chosen = chosen.includes(v) ? chosen.filter((x) => x !== v) : [...chosen, v]; input.value = ""; drawChips(); draw(true); }
      changed();
    };
    input.addEventListener("click", () => { if (options.hidden) { input.select(); draw(true); } });
    input.addEventListener("input", (e) => { e.stopPropagation(); if (!many && input.value === "" && chosen.length > 0) { chosen = []; changed(); } draw(false); });
    input.addEventListener("blur", close);
    input.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (options.hidden) { draw(true); }
        if (shown.length > 0) { at = (at + (e.key === "ArrowDown" ? 1 : at < 0 ? 0 : -1) + shown.length) % shown.length; mark(); }
      } else if (e.key === "Enter" && !options.hidden) { e.preventDefault(); e.stopPropagation(); if (at >= 0) pick(shown[at].value); else close(); }
      else if (e.key === "Escape" && !options.hidden) { e.preventDefault(); close(); }
    });
    const set = (v) => { chosen = (Array.isArray(v) ? v : v === undefined || v === null || v === "" ? [] : [v]).map(String).filter((x) => f.choices.some((c) => c.value === x)); drawChips(); close(); };
    set(value);
    return { node: el("div", { class: "ask" }, chips, el("div", { class: "pick" }, icon("search"), input, options)), target: input, set, focus: () => input.focus(), get: () => (many ? [...chosen] : chosen[0] || "") };
  }

  const WHY = {
    virus: "A virus was found in this file", unchecked: "The virus check could not be completed. Remove the file or add it again later",
    too_large_to_check: "The file is too large for the virus check",
  };

  /** The end of a file's name, which stands beside it as a picture would. */
  const kind = (name) => (/\.([a-z0-9]{1,4})$/i.exec(name) || ["", "file"])[1].toUpperCase();

  function fileControl(f, id, limit, changed) {
    const most = f.max_files || 1, each = Math.min(f.max_bytes || limit, limit), words = kinds(f.accept || []);
    let files = [], left = 0;
    const rows = el("ul"), said = el("p", { class: "quiet", role: "status", hidden: true });
    const input = el("input", { type: "file", id, name: f.name, multiple: most > 1, accept: (f.accept || []).join(",") || null, tabindex: "-1", "aria-hidden": "true", onchange: () => { add([...input.files]); input.value = ""; } });
    const button = el("button", { type: "button", class: "btn", onclick: () => input.click() });
    const drop = el("div", { class: "drop" }, el("span", { text: "Drop files here, or" }), button, input);
    const fits = (type) => !f.accept || f.accept.length === 0 || !type || f.accept.some((a) => a === type || (a.endsWith("/*") && type.startsWith(a.slice(0, -1))));
    const reason = (file) => (!fits(file.type) ? `Only ${words} are accepted` : file.size > each ? `Larger than ${bytes(each)}` : "");
    const good = () => files.filter((x) => !x.why).length;
    function draw(focus) {
      rows.replaceChildren(...files.map((x, i) => el("li", null, el("i", { "aria-hidden": "true", text: kind(x.file.name) }), el("span", null, el("b", { text: x.file.name }), el("span", x.why ? { class: "error", text: x.why } : { class: "quiet", text: bytes(x.file.size) })),
        el("button", { type: "button", class: "icon-btn", "aria-label": `Remove ${x.file.name}`, onclick: () => { files.splice(i, 1); left = 0; draw(true); changed(); } }, icon("x")))));
      rows.hidden = files.length === 0;
      drop.hidden = good() >= most;
      button.textContent = files.length > 0 ? "Add more" : most > 1 ? "Select files" : "Select a file";
      said.hidden = left === 0;
      said.textContent = left === 0 ? "" : `${count(left, "file was", "files were")} left out. Up to ${count(most, "file", "files")} can be sent.`;
      if (focus) out.focus();
    }
    function add(chosen) {
      left = 0;
      for (const file of chosen) {
        if (files.some((x) => x.file.name === file.name && x.file.size === file.size)) continue;
        const why = reason(file);
        if (!why && good() >= most) { left++; continue; }
        files.push({ file, why });
      }
      draw(true); changed();
    }
    drop.addEventListener("dragover", (e) => { e.preventDefault(); drop.classList.add("over"); });
    drop.addEventListener("dragleave", () => drop.classList.remove("over"));
    drop.addEventListener("drop", (e) => { e.preventDefault(); drop.classList.remove("over"); add([...e.dataTransfer.files]); });
    const size = () => files.reduce((sum, x) => sum + (x.why ? 0 : x.file.size), 0);
    const out = {
      node: el("div", { class: "files" }, rows, said, drop), target: button, size, set: (v) => { files = v || []; left = 0; draw(); }, get: () => files,
      focus: () => { const bad = files.findIndex((x) => x.why); (bad >= 0 ? rows.children[bad].querySelector("button") : drop.hidden ? rows.lastChild.querySelector("button") : button).focus(); },
      refuse: (faults) => { for (const x of faults) if (files[x.index]) files[x.index].why = WHY[x.reason] || (x.reason === "size" ? `Larger than ${bytes(each)}` : words ? `Only ${words} are accepted` : "This file is not accepted"); draw(); },
      help: [capital(words || "any kind of file"), most > 1 ? `up to ${most} files` : "one file", each < limit ? (most > 1 ? `up to ${bytes(each)} each` : `up to ${bytes(each)}`) : "", most > 1 || each >= limit ? `${bytes(limit)} in total` : ""].filter(Boolean).join(", ").replace("one file, " + bytes(limit) + " in total", "one file, up to " + bytes(limit)) + ".",
    };
    draw();
    return out;
  }

  function boxControl(f, id, value, changed) {
    const input = el("input", { type: "checkbox", id, name: f.name, value: "true", onchange: changed });
    const set = (v) => { input.checked = v === true || v === "true"; };
    set(value);
    return { node: input, target: input, set, get: () => (input.checked ? "true" : "false"), focus: () => input.focus() };
  }

  function control(f, id, value, limit, changed) {
    switch (f.type) {
      case "file": return fileControl(f, id, limit, changed);
      case "checkbox": return boxControl(f, id, value, changed);
      case "single_choice": return f.choices.length <= RADIOS ? choiceControl(f, id, value, changed) : f.choices.length <= SEARCHED ? selectControl(f, id, value, changed) : searchControl(f, id, value, changed);
      case "multiple_choice": return f.choices.length <= BOXES ? choiceControl(f, id, value, changed) : searchControl(f, id, value, changed);
      default: return textControl(f, id, value, changed);
    }
  }

  /** The limits a question has, under its label. */
  function limits(f, c) {
    if (f.type === "file") return c.help;
    if (f.type === "number") return range(f);
    const usual = f.type !== "long_text" && f.max_length === 1000;
    return (f.type === "text" || f.type === "long_text") && f.max_length && !usual ? `Up to ${num(f.max_length)} characters.` : "";
  }

  /** What is wrong with an answer that was given, "" for nothing. */
  function wrong(f, v, total, limit) {
    if (f.type === "file") {
      if (v.some((x) => x.why)) return "Remove the files that are not accepted.";
      return total() > limit ? `The files are ${bytes(total())} in total. The limit is ${bytes(limit)}. Remove one or more files.` : "";
    }
    if (f.type === "email" && !MAIL.test(v)) return "Enter a valid email address, such as name@example.com.";
    if (f.type === "number") {
      const n = parse(v);
      if (Number.isNaN(n)) return "Enter a valid number.";
      return (f.min !== undefined && n < f.min) || (f.max !== undefined && n > f.max) ? `Enter a number: ${range(f)}` : "";
    }
    if (typeof v === "string" && f.max_length && length(v) > f.max_length && f.type !== "single_choice") return `The limit is ${num(f.max_length)} characters. Remove ${num(length(v) - f.max_length)}.`;
    return "";
  }

  /**
   * One question of the form. env: limit is the most bytes a submission may
   * have, total what all its files have, preview whether its author reads it,
   * changed is called when the person changes the answer.
   */
  function field(f, value, env) {
    if (f.type === "hidden") {
      const hidden = el("input", { type: "hidden", name: f.name });
      hidden.value = value === undefined || value === null ? "" : String(value);
      return { f, node: hidden, hidden: true, get: () => hidden.value, set: () => {}, check: () => "", show: () => {}, focus: () => {}, tidy: () => {} };
    }
    const id = `f-${f.name}`, label = f.label || f.name, box = f.type === "checkbox";
    const group = f.type === "multiple_choice" || f.type === "file" || (f.type === "single_choice" && f.choices.length <= RADIOS);
    const searched = f.type === "multiple_choice" && f.choices.length > BOXES;
    const error = el("p", { class: "error", id: `${id}-error`, role: "alert", hidden: true });
    const counter = el("p", { class: "quiet", role: "status", hidden: true });
    const extra = el("div");
    let message = "", touched = false;
    const count2 = () => {
      const over = typeof c.get() === "string" && f.max_length ? f.max_length - length(c.get()) : Infinity;
      counter.hidden = !(over >= 0 && over <= Math.max(20, f.max_length / 10) && c.get() !== "" && (f.type === "text" || f.type === "long_text"));
      counter.textContent = counter.hidden ? "" : `${count(over, "character", "characters")} left.`;
      const more = c.extra ? c.extra() : null;
      extra.replaceChildren(...(more ? [el("button", { type: "button", class: "text-btn", text: more.text, onclick: () => { more.act(); changed(); } })] : []));
    };
    const changed = () => { touched = true; count2(); if (message) show(check(true)); env.changed(); };
    const c = control(f, id, value, env.limit, changed);
    const blank = () => { const v = c.get(); return box ? v !== "true" : v.length === 0; };
    const check = (all) => { if (blank()) return all && f.required ? MISSING[f.type] || "Enter an answer." : ""; return wrong(f, c.get(), env.total, env.limit); };
    const helpId = `${id}-help`, lines = [f.help || "", limits(f, c)].filter(Boolean);
    const help = lines.length > 0 || (box && f.required) ? el("div", { class: "quiet", id: helpId }, long(lines.join(" ")), box && f.required && !f.help ? "Required to submit the form." : "") : null;
    const unnamed = env.preview && !f.label ? el("p", { class: "warn-text", text: "This question has no label. The name from your code is shown instead." }) : null;
    function show(text) {
      message = text;
      error.textContent = text; error.hidden = !text;
      if (text) c.target.setAttribute("aria-invalid", "true"); else c.target.removeAttribute("aria-invalid");
      c.target.setAttribute("aria-describedby", [text ? error.id : "", help ? helpId : ""].filter(Boolean).join(" "));
      if (!text && !help) c.target.removeAttribute("aria-describedby");
    }
    const optional = !f.required && !box ? el("span", { class: "quiet", text: "Optional" }) : null;
    let node;
    if (box) {
      node = el("div", { class: "ask" }, el("label", { class: "option", for: id }, c.node, el("b", { text: label })), unnamed, help, error);
    } else if (group) {
      const head = el(searched ? "label" : "span", { id: `${id}-label`, text: label, for: searched ? id : null });
      if (!searched) { c.node.setAttribute("role", f.type === "single_choice" ? "radiogroup" : "group"); c.node.setAttribute("aria-labelledby", `${id}-label`); }
      node = el("div", { class: "ask" }, el("div", { class: "label" }, head, optional), unnamed, help, c.node, extra, error);
    } else {
      node = el("div", { class: "ask" }, el("div", { class: "label" }, el("label", { for: id, text: label }), optional), unnamed, help, c.node, counter, error);
      if (f.required) c.target.setAttribute("aria-required", "true");
    }
    if (f.type === "file") c.target.setAttribute("aria-describedby", helpId);
    node.addEventListener("focusout", (e) => {
      if (node.contains(e.relatedTarget)) return;
      if (c.tidy) c.tidy();
      settled(() => { if (touched) show(check(false) || (message ? check(true) : "")); });
    });
    show(""); count2();
    return { f, node, label, get: c.get, set: (v) => { c.set(v); touched = false; show(""); count2(); }, check, show, focus: c.focus, size: c.size, refuse: c.refuse, blank, tidy: c.tidy || (() => {}), text: () => read(f, c.get()) };
  }

  /** A long help text, shown whole when asked for. */
  function long(text) {
    if (length(text) <= 240) return text;
    const start = el("span", { text: `${[...text].slice(0, 200).join("")}… ` });
    const button = el("button", { type: "button", class: "text-btn", "aria-expanded": "false", text: "Show all", onclick: () => {
      const open = button.getAttribute("aria-expanded") === "true";
      button.setAttribute("aria-expanded", String(!open)); button.textContent = open ? "Show all" : "Show less";
      start.textContent = open ? `${[...text].slice(0, 200).join("")}… ` : `${text} `;
    } });
    return el("span", null, start, button);
  }

  /** An answer as a person reads it back. */
  function read(f, v) {
    const name = (x) => { const c = (f.choices || []).find((y) => y.value === x); return c ? c.label || c.value : x; };
    if (f.type === "checkbox") return v === "true" ? "Yes" : "No";
    if (v.length === 0) return f.type === "file" ? "None" : "No answer";
    if (f.type === "file") return v.map((x) => x.file.name).join("\n");
    if (f.type === "date") return day(v);
    if (f.type === "multiple_choice") return v.map(name).join(", ");
    return f.type === "single_choice" ? name(v) : v;
  }

  window.PlatformFormFields = { el, icon, field, bytes, count };
})();
