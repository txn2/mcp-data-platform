# Before a site goes public

A site can serve and render correctly and still feel unfinished to the people
who use it: no icon in the browser tab, a bare link when someone shares it, a
menu a keyboard cannot reach. This page lists what every public site should have
before its first promote to a public domain, how each is done on this platform,
and how to check it. Work through it on `dev`, then give the person the list of
what they still have to supply.

```mermaid
flowchart LR
  D["dev<br/>build and check"] --> C["This checklist<br/>done on dev"]
  C --> P["The person promotes<br/>and adds the public domain"]
  P --> L["Check again<br/>on the public address"]
```

## What you do, and what the person gives you

Do these without being asked, on every site:

- The tags in every page's `<head>`: title, description, canonical, Open Graph
  and card tags, theme color, icons and the manifest.
- `sitemap.xml`, `robots.txt`, a `404.html` and a `_headers` file.
- Structured data where the site has an organization, a place, an event, an
  article or a product.
- The accessibility points a rule can check, fixed until a capture reports none.
- Images sized for the web (mcp:knowledge_page:platform-fast-sites).

Ask the person, once, for what only they can give you, and use a clear
placeholder until they do:

| You need | Until then |
|---|---|
| The logo or brand files for the icons | A plain letter mark in the brand color |
| The public domain, and which of `www` or the bare domain is the one people use | `https://www.example.com` in the templates |
| Whether the site uses analytics, and its ID | No analytics, no consent banner |
| The privacy text and contact for privacy questions | A privacy page that says the text is coming |
| Which regions the visitors are in, if consent rules apply | Consent asked before any analytics loads |
| The image a shared link shows | The logo on the brand color, 1200 × 630 |
| A search engine's site verification code | Nothing; it is added when they have one |

The legal text is always the site owner's. Never write a privacy policy or
cookie policy and present it as final.

## Why the public address matters

Every address on the pages domain (the main address and each `<site>--<env>`)
asks for a sign-in and answers `X-Robots-Tag: noindex`. A link preview, a
crawler and a search engine's console never see those addresses. So:

- Every absolute address a page names (`canonical`, `og:image`, `og:url`, the
  sitemap, `robots.txt`) names the **public domain**, never the dev address.
  Set it once, in the layout, as `origin` below.
- Link previews, search console checks and crawl reports only work after the
  person has promoted and made a domain public. Check the tags on `dev` by
  reading the HTML, and the previews again once the site is live.

## The release

These files make a small site with layouts and one content folder. Each is an
ordinary file in the release: `robots.txt`, `sitemap.xml`, the icons and
`404.html` are served at those addresses like any other file.

```html _layouts/base.html
{% assign origin = "https://www.example.com" -%}
{% assign title = item.title | default: page.title -%}
{% assign description = item.summary | default: page.description -%}
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{ title }} | Harbor Dental</title>
<meta name="description" content="{{ description }}">
{% if page.robots %}<meta name="robots" content="{{ page.robots }}">
{% else %}<link rel="canonical" href="{{ origin }}{{ page.url }}">
{% endif -%}
<meta property="og:type" content="website">
<meta property="og:site_name" content="Harbor Dental">
<meta property="og:title" content="{{ title }}">
<meta property="og:description" content="{{ description }}">
<meta property="og:url" content="{{ origin }}{{ page.url }}">
<meta property="og:image" content="{{ origin }}/share.png">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">
<meta name="theme-color" content="#0b5d7a">
<link rel="icon" href="/favicon.ico" sizes="32x32">
<link rel="icon" href="/icon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<link rel="manifest" href="/site.webmanifest">
<link rel="stylesheet" href="/site.css">
<script src="/consent.js" defer></script>
</head>
<body>
<a class="skip" href="#main">Skip to content</a>
<header><a href="/">Harbor Dental</a>
<nav aria-label="Main"><a href="/about/">About</a> <a href="/contact/">Contact</a></nav></header>
<main id="main">{{ content }}</main>
<footer><a href="/privacy/">Privacy</a> <button type="button" data-consent-settings>Cookie settings</button></footer>
<div id="consent" role="region" aria-label="Cookie consent" hidden>
<p>We would like to count visits to see which pages help. Nothing is counted unless you allow it.</p>
<button type="button" data-consent="yes">Allow</button> <button type="button" data-consent="no">No thanks</button>
</div>
</body>
</html>
```

```html index.html
---
layout: base
title: Home
description: Family dentistry by the harbor, open six days a week.
---
<h1>Harbor Dental</h1>
<p>Family dentistry by the harbor.</p>
<script type="application/ld+json">
{"@context": "https://schema.org", "@type": "Dentist", "name": "Harbor Dental",
 "url": "https://www.example.com/", "logo": "https://www.example.com/icon-512.png",
 "telephone": "+1-555-0100",
 "address": {"@type": "PostalAddress", "streetAddress": "1 Pier Road", "addressLocality": "Harbor Town", "postalCode": "00000", "addressCountry": "US"} }
</script>
```

```html page.html
---
layout: base
for_each: pages
permalink: /{{ item.slug }}/
---
<h1>{{ item.title }}</h1>
{{ item.body }}
```

```html privacy/index.html
---
layout: base
title: Privacy
description: How Harbor Dental handles the information you give us.
---
<h1>Privacy</h1>
<p>[The site owner's privacy text goes here.]</p>
```

```html 404.html
---
layout: base
title: Page not found
description: This page does not exist.
robots: noindex
---
<h1>We can't find that page</h1>
<p><a href="/">Go to the home page</a></p>
```

```xml sitemap.xml
---
---
<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>https://www.example.com/</loc></url>
<url><loc>https://www.example.com/privacy/</loc></url>
{% for p in site.data.pages %}<url><loc>https://www.example.com/{{ p.slug }}/</loc></url>
{% endfor -%}
</urlset>
```

```text robots.txt
User-agent: *
Allow: /
Sitemap: https://www.example.com/sitemap.xml
```

```json site.webmanifest
{"name": "Harbor Dental", "short_name": "Harbor", "start_url": "/", "display": "browser",
 "theme_color": "#0b5d7a", "background_color": "#ffffff",
 "icons": [{"src": "/icon-192.png", "sizes": "192x192", "type": "image/png"},
           {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png"}]}
```

```js consent.js
// Loads the analytics tag only after the visitor allows it, and remembers the choice.
const KEY = "consent-analytics";
const box = () => document.getElementById("consent");
function load() {
  const s = document.createElement("script");
  s.src = "https://analytics.example.net/tag.js";
  s.dataset.site = "ANALYTICS-ID";
  s.defer = true;
  document.head.append(s);
}
function ask() { box().hidden = false; }
document.addEventListener("DOMContentLoaded", () => {
  const choice = localStorage.getItem(KEY);
  if (choice === "yes") load();
  if (choice === null) ask();
  document.querySelector("[data-consent-settings]")?.addEventListener("click", ask);
  box().addEventListener("click", (e) => {
    const value = e.target.dataset?.consent;
    if (!value) return;
    localStorage.setItem(KEY, value);
    box().hidden = true;
    if (value === "yes") load();
  });
});
```

```text _headers
/*
  Content-Security-Policy: default-src 'self'; script-src 'self' https://analytics.example.net; connect-src 'self' https://analytics.example.net; img-src 'self' data:; frame-ancestors 'self'
  Permissions-Policy: camera=(), microphone=(), geolocation=()
/reset/*
  Referrer-Policy: no-referrer
```

```text _redirects
/about-us /about/ 301
```

Each page's record lives in the mounted content folder (`content: true`), one
file a page: `pages/about.json` holding
`{"title": "About", "summary": "Who we are.", "body": "<p>...</p>"}` is
`/about/`, and the sitemap lists it the moment the file is written. The icon
files (`favicon.ico`, `icon.svg`, `apple-touch-icon.png`, `icon-192.png`,
`icon-512.png`) and `share.png` go in the release beside these.

## Identity

| Item | How | Check |
|---|---|---|
| Favicon | `favicon.ico` (32 × 32) and `icon.svg` at the root, both linked | The tab shows it in a capture of the page at desktop width |
| Touch icon | `apple-touch-icon.png`, 180 × 180, no transparency | `manage_asset action=get_content rendered=true` shows the link |
| Web manifest | `site.webmanifest` with the 192 and 512 icons | Read it back by its address on `dev` |
| Theme color | `<meta name="theme-color">` in the layout | In the rendered HTML |

Make the icon from the person's logo when they give one. A letter in the brand
color, drawn as an SVG, is the placeholder until then.

## Sharing and search

| Item | How | Check |
|---|---|---|
| A title and description on every page | Front matter or the record, read by the layout | `manage_asset action=get_content rendered=true` on each kind of page |
| Open Graph and card tags | The layout; the image absolute, 1200 × 630, under 1 MB | The same, then a link preview tool after it is public |
| Canonical | `{{ origin }}{{ page.url }}` in the layout; `robots: noindex` in front matter instead, for a page search should leave out such as `404.html` | Each kind of page names itself, on the public domain |
| `sitemap.xml` | Rendered from the content records, absolute addresses | Read it by its address; every page people should find is in it |
| `robots.txt` | A release file naming the sitemap | Read it by its address |
| Structured data | A JSON-LD block for the organization, place, event, article or product the page is about | Valid JSON in the rendered HTML; a rich-result test once it is public |
| Search console | The verification file or tag the person's search engine gives them, in the release | After it is public, in their console |

A record's text is escaped for wherever the template puts it, inside a JSON-LD
block too, so a title holding a quote stays valid JSON.

## Accessibility

Aim for WCAG 2.2 AA. A rule set finds part of it; the rest needs a person.

`manage_site command=capture site=<site> path=/ accessibility=true` runs the
platform's accessibility rules on the page as drawn and lists each problem with
its rule, impact and a selector. Run it on each kind of page, at `size=phone`
and `size=desktop` (contrast and hidden elements change with the layout), and
with `steps` that open the menu and any dialog, since a closed menu is not
checked. Fix until it reports none.

Check up to 10 pages in one call, with no pictures:
`manage_site command=capture site=<site> paths=["/", "/guides/", "/search/"]
sizes=["phone", "desktop"] accessibility=true pictures=false`. Each page and size
has its totals and its own problems, and a problem on several pages (usually a
shared template) is listed once in `repeated_problems` with the pages it is on:
fix it once. Each page counts against your captures a minute.

What a rule checks and you fix:

- Every image has `alt`, empty (`alt=""`) when it is decoration.
- Every button and link has a name; every field has a `<label>`.
- Text has a contrast of 4.5:1 (3:1 for large text and for icons).
- Headings go down one level at a time, and each page has one `<h1>`.
- `<html lang>` is set; the page has a `<main>` and the skip link reaches it.
- Targets people tap are at least 24 × 24 pixels.

What you do by construction, because a rule cannot see it:

- Everything works with a keyboard alone: real `<button>` and `<a href>`, never
  a clickable `<div>`; focus is visible; a menu opens with Enter and closes with
  Escape. A capture cannot press keys, so read the markup for each control.
- Motion respects `prefers-reduced-motion`; nothing flashes.
- A form says what went wrong next to the field, in words.

What the person checks, because it needs judgment: that each `alt` says what the
picture shows, that captions and transcripts exist for video and audio, that
the reading order makes sense, and that the site works with a screen reader.
Tell them so; do not report the site as accessible on a rule set alone.

## Privacy

- **Consent before tags.** An analytics or advertising tag loads only after the
  visitor allows it, as `consent.js` does, and the visitor can change their mind
  from the footer. Without analytics, there is no banner to show.
- **A privacy page** at `/privacy/`, linked from every page. Its text is the
  site owner's: put a placeholder and tell them.
- **Where a choice or a message is kept.** A release has nothing of its own to
  store anything in. A visitor's consent lives in their browser; anything the
  site must keep, such as a sign-up or a record of consent, is sent to a
  platform form or an endpoint, which stores it
  (mcp:knowledge_page:platform-applications).
- **The policy lists the analytics origin.** `_headers` allows the analytics
  script's origin in `script-src` and `connect-src`, and nothing else from
  outside the site.

## Forms

- Send a real submission through every form on `dev` and read it back where the
  submissions are stored, before the person promotes.
- A form anyone can send takes a bot check, and its endpoint a per-address
  limit (mcp:knowledge_page:platform-building-a-website).
- A platform form framed on the site needs the site's public origin in the
  binding's `allowed_origins`; check the form draws in a capture of the page.
- Check a form's save through the real page on `dev`: `manage_site
  command=capture allow_writes=true` with steps that fill and click it runs the
  page's writes to its own endpoints as you, and `writes` lists each with its
  status. A form that posts to `/endpoints/<name>` at the platform's address is
  sent as a visitor's, once the endpoint's `allowed_origins` lists the `dev`
  address. Either way the submission is stored as a real one: fill in values
  the person can find and remove, and tell them.
- Tell the person who receives each submission and where they find it.

## Serving

| Item | How | Check |
|---|---|---|
| One canonical host | `set_domain primary: true` on the domain people use, `mode: redirect` on the other | The other host answers a permanent redirect, path kept |
| A not-found page | `404.html` in the release | A capture of a path that does not exist shows it |
| Headers | `_headers`, from the list mcp:knowledge_page:platform-pages-and-sites gives (`Content-Security-Policy`, `Permissions-Policy`, `Referrer-Policy`, the cross-origin policies, `X-Frame-Options`); everything else is the platform's | Read a page's answer on `dev` |
| Moved pages | `_redirects`, one line each | Each old address answers the redirect |
| Images sized for the web | Every size made once (mcp:knowledge_page:platform-fast-sites) | `manage_site command=capture loaded=true` at phone and desktop lists the file each picture chose |
| The page at every width | `width` on a capture, either side of each breakpoint the CSS uses | The layout changes where it should and nothing runs off the screen |

## Before the promote

1. Every item above is done on `dev`, or listed as waiting on the person.
2. A capture of each kind of page at phone and desktop, with `accessibility=true`,
   reports nothing to fix.
3. The rendered HTML of each kind of page holds its title, description,
   canonical and share tags, all naming the public domain.
4. Give the person the dev address, the list of what they still have to supply,
   and what to look at. They promote, and add or make public the domain.
5. Once it is public: a link preview of the home page, the sitemap in their
   search console, and one test submission through each form.

What the site is, which kind to build and where content goes:
mcp:knowledge_page:platform-building-a-website. The editor and content records:
mcp:knowledge_page:platform-building-a-cms.
