# Fast sites

The platform serves a site's files from memory, compressed, and keeps a database out
of the path. What is left is what the page asks for. A page built this way shows its
main content in about a second on a phone.

```mermaid
flowchart LR
  P["A photo is added"] -- "once" --> I["the image service"] --> F["480, 960, 1600<br/>AVIF and WebP"]
  V["A phone"] -- "one request" --> H["The page, complete<br/>from memory"]
  H -- "then the 480 file" --> F
```

## The page is complete as served

Everything a visitor came to read is in the HTML. Text that a script fetches after
the page opens shows late, and a link preview never sees it.

- Content comes from a template and a record, not from `fetch`:
  mcp:knowledge_page:platform-building-a-website.
- `<title>`, `description`, `og:title` and `og:image` are in the HTML of every page.
- One stylesheet in `<head>`. Every script is `type="module"` or `defer`.
- No framework for a page people read. A menu, a form or a carousel is a few lines of
  script, or CSS. A bundle of React is for an application people work in; split its
  routes with `import()` and set `budgets` in `_build.json`.

## Images

Images are most of a page's weight. The platform does not resize them, so a photo is
made in its sizes **once, when it is added**, never when a visitor asks for it.

1. Find the deployment's image service with `list_connections`, and how it is called
   with `api_discover`. **Where there is none, say so**, and ask for photos already
   sized, at most 1600 pixels wide and 300 KB.
2. Give the service a link to the original (`manage_resource action=download_link`)
   and one it delivers to (`action=upload_link` with `max_files`, into the mounted
   media folder). No image passes through a script or a tool call.
3. Ask for widths 480, 960 and 1600 in AVIF and in WebP.
4. Put a content hash in each name (`pier.3f2a9c1b-480.webp`): on a public address the
   browser then keeps it for good. A changed photo is a new name. The hash needs a
   letter: a name of digits alone may be a date or a product number, and is not kept.
5. Keep each file's address, width and height in the record, and write:

```html
<picture>
  <source type="image/avif" sizes="(min-width: 48rem) 48rem, 100vw"
    srcset="/media/pier.3f2a9c1b-480.avif 480w, /media/pier.3f2a9c1b-960.avif 960w, /media/pier.3f2a9c1b-1600.avif 1600w">
  <source type="image/webp" sizes="(min-width: 48rem) 48rem, 100vw"
    srcset="/media/pier.3f2a9c1b-480.webp 480w, /media/pier.3f2a9c1b-960.webp 960w, /media/pier.3f2a9c1b-1600.webp 1600w">
  <img src="/media/pier.3f2a9c1b-1600.webp" width="1600" height="1067" alt="The pier at dawn" loading="lazy" decoding="async">
</picture>
```

`sizes` says how wide the picture is drawn, so a phone takes 480 or 960 and not 1600.
`width` and `height` hold its place, so text does not jump. Leave `loading="lazy"` off
the first picture on the page and give that one `fetchpriority="high"`.

A complete editor that does all of this is in mcp:knowledge_page:platform-building-a-cms.

## Fonts

`font-family: system-ui, sans-serif` costs nothing. For a brand font: one or two
WOFF2 files in the release, named with a hash, subset to the letters used, with

```html
<link rel="preload" href="/fonts/brand.5d1e8f02.woff2" as="font" type="font/woff2" crossorigin>
<style>@font-face { font-family: Brand; src: url(/fonts/brand.5d1e8f02.woff2) format("woff2"); font-display: swap; }</style>
```

## Data files

A search index or a finder's data is a JSON file (a template makes it, or a mounted
folder holds it). Keep only the fields the page shows, load it when the visitor
first types, and split it when it passes about 500 KB. The platform compresses it.

## What the browser keeps

| File | How it is kept |
|---|---|
| A name with a content hash, and `/_chunks/` | For good, on a public address |
| Every other page and file | Asked about each time, and answered 304 with no body when unchanged |
| A private address | By that person's browser alone |

With a CDN in front of the deployment, `set_environment shared_cache_seconds=10` lets
it hold public pages for that long. A promote, a content edit, or making a domain
private can then take that long to show.

## Check it

1. Open the dev address on a phone-sized screen (375 pixels). Nothing scrolls
   sideways, and nothing moves as it loads.
2. Read the HTML itself (`manage_site command=get_content rendered=true`): the text a
   visitor wants is there.
3. Look at what loads: under 100 KB of script, under 500 KB in all for the first
   screen, no image wider than twice what it is drawn at.
4. Before it goes public, the rest of what a finished site needs is on
   mcp:knowledge_page:platform-site-launch-checklist.
5. After it is live, `manage_site get` gives the last day's `traffic`: p95 in
   milliseconds, and how much was answered from memory.
