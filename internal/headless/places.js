(function (marked) {
  var kinds = { a: "link", button: "button", select: "field", textarea: "field", img: "picture", svg: "picture", picture: "picture", video: "picture", canvas: "picture", h1: "heading", h2: "heading", h3: "heading" };
  var pressed = { submit: 1, button: 1, reset: 1, image: 1 };
  function plain(s) { return String(s || "").replace(/\s+/g, " ").trim().slice(0, 120); }
  function kind(e) {
    var role = e.getAttribute("role");
    if (e.localName === "input") return e.type === "hidden" ? "" : pressed[e.type] ? "button" : "field";
    if (role === "button" || role === "link") return role;
    return kinds[e.localName] || "";
  }
  function box(e) {
    var r = e.getBoundingClientRect();
    return { x: Math.round(r.left + scrollX), y: Math.round(r.top + scrollY), width: Math.round(r.width), height: Math.round(r.height) };
  }
  function shown(e) {
    var r = e.getBoundingClientRect(), s = getComputedStyle(e);
    return r.width > 0 && r.height > 0 && s.visibility !== "hidden" && s.display !== "none";
  }
  function byId(id) { return id && document.querySelectorAll("#" + CSS.escape(id)).length === 1 ? "#" + CSS.escape(id) : ""; }
  function selector(e) {
    var parts = [];
    for (; e && e.nodeType === 1 && e !== document.documentElement; e = e.parentElement) {
      if (byId(e.id)) { parts.unshift(byId(e.id)); break; }
      if (e === document.body) { parts.unshift("body"); break; }
      var n = 1;
      for (var s = e.previousElementSibling; s; s = s.previousElementSibling) if (s.localName === e.localName) n++;
      parts.unshift(CSS.escape(e.localName) + ":nth-of-type(" + n + ")");
    }
    return parts.join(" > ");
  }
  // What somebody typed into a field is never read: only its label.
  function name(e, k) {
    var by = (e.getAttribute("aria-labelledby") || "").split(/\s+/).map(function (id) { var l = id && document.getElementById(id); return l ? l.textContent : ""; }).join(" ");
    var own = k === "field" ? (e.labels && e.labels[0] ? e.labels[0].textContent : "") || e.getAttribute("placeholder") || e.getAttribute("name")
      : k === "picture" ? e.getAttribute("alt") : e.localName === "input" ? e.getAttribute("value") || e.getAttribute("alt") : e.innerText;
    var inner = k !== "field" && e.querySelector ? e.querySelector("img[alt]") : null;
    return plain(e.getAttribute("aria-label")) || plain(by) || plain(own) || plain(e.getAttribute("title")) || plain(inner && inner.getAttribute("alt"));
  }
  function place(e) { var k = kind(e), b = box(e); b.kind = k; b.name = name(e, k); return b; }
  var out = { elements: [], total: 0, marked: {} };
  document.querySelectorAll("a[href],button,input,select,textarea,[role=button],[role=link],img,picture,svg,video,canvas,h1,h2,h3").forEach(function (e) {
    var k = kind(e);
    if (!k || !shown(e) || (e.localName === "svg" && e.parentElement && e.parentElement.closest("a,button,svg")) || (e.localName === "img" && e.closest("picture"))) return;
    out.total++;
    if (out.elements.length >= 300) return;
    var p = place(e);
    p.selector = selector(e);
    out.elements.push(p);
  });
  marked.forEach(function (s) {
    try { var e = document.querySelector(s); if (e && shown(e)) out.marked[s] = place(e); } catch (x) { /* not a selector */ }
  });
  return JSON.stringify(out);
})
