# PagePlayer design foundation — handoff

A single foundation layer for the marketing site (`web/site`), the app
(`web/app`) and the operator console (`web/console`). It replaces three
partially-duplicated stylesheets with three files that each own one job.

It is installed at `web/shared/foundation/`, inside the repo. `web/shared/` is
already embedded (`//go:embed app console shared site`) and already served at
`/ui`, so neither `web/ui.go` nor `internal/api/routes.go` needed a change.

```
web/shared/foundation/styleguide.html    the whole system in one page
web/shared/foundation/styleguide.css     styleguide-only layout
web/shared/foundation/styleguide.js      styleguide-only interaction (theme switch, dialog, toasts)
web/shared/foundation/tokens.css         colour, type, space, radius, motion — the only source
web/shared/foundation/base.css           reset, document defaults, semantic headings
web/shared/foundation/components.css     one component set
web/shared/fonts/                        Allo + Geist Mono woff2 and their OFL licences
```

The styleguide's layout and its demo behaviour live in those two side files
rather than inline: `/ui` is served under `StaticHeaders`, whose CSP has no
`'unsafe-inline'`, so an inline `<style>` or `<script>` in the page would be
blocked by `default-src 'self'`. Nothing else in the product loads them.

Load order is fixed: `tokens.css` → `base.css` → `components.css`.

**To see it:** run the app and open `/ui/foundation/styleguide.html` — palette,
type scale, spacing, every component in every state, and a working day/night
switch. (Opening the file from disk also works for layout, but the fonts fall
back: browsers refuse `@font-face` requests from a `file://` page.)

**To link it from a page**, use the served paths — `/ui` maps to `web/shared/`:

```html
<link rel="stylesheet" href="/ui/foundation/tokens.css">
<link rel="stylesheet" href="/ui/foundation/base.css">
<link rel="stylesheet" href="/ui/foundation/components.css">
```

`tokens.css` resolves its faces as `../fonts/`, i.e. `/ui/fonts/`, which is the
`web/shared/fonts/` directory the app already ships — so the layer carries no
font copies of its own. Keep those two folders siblings if you ever move it.

---

## 1. What was actually wrong

The complaint was that the UI "seems off". Measuring the eight stylesheets
under `web/` (excluding `picker/picker.css`, which is a separate embed) gives
one cause, not many:

| Symptom | Measured in `web/**/*.css` |
| --- | --- |
| Font sizes | **43 distinct expressions** — 29 fixed literals (7.5, 9, 9.5, 10.5, 11.5, 12.5, 13.5, 14.5, 15.5, 16.5 …) plus **14 one-off `clamp()`es** |
| `clamp()` calls in total | 29, no two of which share a curve |
| Border radii | **13 distinct values** (1, 2, 3, 4, 8, 12, 14, 37, 46, 50%, 999px, …) |
| Token source | `--display`, `--mono`, `--gutter`, `--ease-out`, `--t-press`, `--t-fade` declared **twice** — `web/shared/ui.css:1-12` and `web/site/assets/site.css:1-8` |
| `.wrap` | Declared in both files at **different widths** (1040px vs 1240px) |
| Buttons | **Three** treatments: `.btn` (ink pill), `.pill` (outlined pill), `.nav-links .signin` (accent wash) |
| `h2` | In `ui.css:40` an `h2` is an **11.5px mono uppercase label**; in `site.css:53` `.h2` is a **52px display title**. One name, two levels. |

That last row is the real reason screens felt unaligned. It was not the palette
— the paper ground and the vermilion mark are doing their job. It was that no
two parts of the product agreed on how big a thing should be, so every screen
invented its own answer.

Shapes (`.wordmark`, `.theme`, `.codeblock`, `.chip`, `.legend`, `.panel`, `.sr`,
`code`, `[hidden]`) were also copied across two or three files, and had already
drifted in padding and size.

---

## 2. What the foundation guarantees

- **Twelve type sizes.** Eight fixed (`--text-2xs` 11 → `--text-2xl` 24) and four
  fluid display steps (`--display-1` 40→80 … `--display-4` 22→28). No component
  declares a `font-size` number; it names a token.
- **One 4px grid.** Fourteen steps from `--space-2xs` (2px) to `--space-9xl`
  (128px). There is no 6px, 10px, 14px or 34px in the new layer.
- **Four radii.** 2 / 3 / 4 / full. 3px is the house radius for controls,
  inputs, cards and dialogs; the pill is reserved for buttons and status dots.
- **One button family** with five intents and every state defined once.
- **One focus ring** — 2px `--focus` at 2px offset, declared once in `base.css`.
- **Two calibrated themes.** Night is measured on its own ground, never derived
  from day by inverting.
- **One motion vocabulary** — four durations and three curves.

---

## 3. Adopting it in three steps

**Step 1 — link it from the shells.** The layer is already in the repo at
`web/shared/foundation/` and already reachable at `/ui/foundation/`. Nothing is
linked yet, so no screen changed appearance. In `web/app/index.html`,
`web/console/index.html` and the site pages, add the three tags above the
existing ones:

```html
<link rel="stylesheet" href="/ui/foundation/tokens.css">
<link rel="stylesheet" href="/ui/foundation/base.css">
<link rel="stylesheet" href="/ui/foundation/components.css">
```

The old files stay linked for one release — the new layer declares no class it
does not also define identically, with the exceptions listed in §5. Adding the
links is the moment to expect visual shift, because `base.css` resets the
document and `components.css` re-declares `.btn`, `.panel`, `.chip`, `.wrap`
and friends.

**Step 2 — delete the duplicated declarations.** These are now dead weight and
are the source of the drift:

- `web/shared/ui.css` lines **1–12** — the whole `:root` block. `tokens.css` owns
  `--display`, `--mono`, `--gutter`, `--ease-*`, `--t-*`.
- `web/site/assets/site.css` lines **1–8** — the same block, a second time.
- `web/site/assets/tokens.css` — keep only the palette half (day/night colour).
  Everything else in that file (`*,*::before,*::after`, `html`, `body`, `a`,
  `::selection`, `:focus-visible`, the `@keyframes`, the reduced-motion block)
  now lives in `base.css`.
- Every local copy of `.wrap`, `.sr`, `.wordmark`, `.theme`, `.codeblock`,
  `.chip`, `.legend`, `.panel`, `.muted`, `.small`, `.lede`, `.kicker`,
  `.masthead` — `components.css` / `base.css` define each once.

**Step 3 — migrate screen by screen.** The next section is the whole mapping.
Nothing in `web/app/*.js`, `web/console/*.js` or `web/shared/*.js` needs to
change for a page to keep working; markup changes are only needed where a
selector changed meaning.

---

## 4. Selector map

| Old | New | Note |
| --- | --- | --- |
| `h2` used as a section label (`ui.css:40`) | `<p class="eyebrow rule">` | **Markup change.** `h2` is a heading again. |
| `.label` (site, 11.5px mono) | `.eyebrow` | |
| `.field-docs` | `.eyebrow.mark` | |
| `.hero-kicker` | `.eyebrow.mark.wide` | |
| `.setting-label` | `.eyebrow` | |
| `.hero-kicker` / `.label` inside a flex row | `.eyebrow` + `.row` | |
| `.display` (40→80) | `.display-1` | Class, any element |
| `.h2` (site, 34→58) | `h2` or `.display-2` | |
| `.page-h1` (38→66) | `.display-2` | |
| `.h2s` (28→40) | `h2` | |
| `.h3` (20px) | `h3` | |
| `.subhead`, `.colophon .set` (italic) | keep, now `--text-lg` / `--text-xl` | |
| `.lede` | `.lede` | Same name, now 17px and capped at `--measure` |
| `.btn` | `.btn` | Unchanged |
| `.btn.quiet` / `.btn.danger` / `.btn.slim` | unchanged | |
| `.pill` | `.pill` or `.btn.quiet` | Same shape, same states |
| `.pill.solid` | `.pill.solid` or `.btn` | |
| `.nav-links .signin` | `.btn.accent` | Now 44px tall, not 6px padding |
| `.btn` at 46px (`.pill`) vs 44px (`.btn`) | 44px | One height; `.btn.lead` is 46px |
| `.dashed-chip` | `.chip` | |
| `.chip.ok` / `.chip.warn` | unchanged | |
| `.card` / `.card .label` / `.card .value` | unchanged | `.value` now `--display-4` |
| `.panel` / `.panel-head` | unchanged, plus `.panel-body` | |
| `.notice` / `.callout` / `.secret` / `[role=alert]` / `[role=status]` | unchanged | |
| `.seg` / `.seg-thumb` / `.dlg` / `.toasts` / `.toast` / `.disclosure` | unchanged | |
| `.empty` / `.table-wrap` / `table` / `th` / `td` | unchanged | |
| `.cards` / `.split` | unchanged | |
| `.mono` / `code` / `.sr` / `[hidden]` / `.wrap` | unchanged | `.wrap` = 1040px |
| site `.wrap` at 1240px | `.wrap.wide` | **Markup change** on marketing pages |
| site `.wrap.wide` at 1320px | `.wrap.max` | |

Selectors that stay in their own files because they are not general: `.ppb*`
(badge, `site/assets/site.css`), `.pg-*`, `.chunk`, `.stamp`, `.sleeve`,
`.term-bar` internals, and everything in `picker/picker.css`.

---

## 5. Behaviour that deliberately changed

- **`.seg button` is 38px tall, not 44px.** The shell adds 3px padding and a
  1.5px border, so the control is 47px overall. The 44px face forced the
  segmented control to 53px and pushed it out of line with the buttons next to
  it. Its tap target still clears 44px.
- **`.btn.slim` gains an invisible 44px hit area** (`::before` centred on the
  34px face), so a small button is still a legal target. Avoid stacking slims
  with less than 8px between them or the hit areas overlap.
- **`body { overflow-x: hidden }` is gone.** It was hiding real layout overflow.
  Pages that relied on it will show a horizontal scrollbar until the offending
  element is fixed — which is the point.
- **Solid accent buttons use `--accent-fill`, not `--accent`.** White on
  `#E8462A` measures **3.73:1** and fails AA for text; that is what the old
  sign-in hover shipped. `--accent-fill` (`#B3321B` day, `#C0281B` night) with
  `--on-accent` measures **5.9:1**. `--accent` remains the fill/rule/graphic
  colour at 3.5:1, which is legal for non-text.
- **`--grain` was dropped.** It was declared in three theme blocks and read
  nowhere; the dot texture uses `--grain-dot`.
- **Inputs are 44px tall with 12px inline padding** (was 9px 11px), and a
  `textarea` is mono at 13px inside a 92px minimum.

---

## 6. Token cheat sheet

```
colour      --paper  --paper-2  --paper-3  --surface
            --ink    --ink-2    --ink-3
            --rule   --border   --pending
            --accent --accent-ink --accent-wash --accent-fill --on-accent
            --teal   --teal-wash --hl
            --danger --danger-hover --on-danger  --focus
            --term-bg --term-fg --term-dim --term-ok
aliases     --bg --bg-sunken --bg-raised --bg-card
            --fg --fg-muted --fg-subtle
            --line --line-strong --line-input
            --signal --signal-text --signal-wash --positive --highlight

type        --font-display --font-body --font-mono   (--display --mono legacy)
            --text-2xs xs sm md base lg xl 2xl
            --display-1 … --display-4
            --weight-regular medium strong
            --leading-tight heading ui prose
            --tracking-display tight label label-wide

space       --space-2xs xs sm md lg xl 2xl 3xl 4xl 5xl 6xl 7xl 8xl 9xl
layout      --gutter --wrap --wrap-wide --wrap-max --measure --measure-tight
            --section-gap --masthead-h --scroll-offset
shape       --radius-xs sm md full   --border-w --border-w-strong --border-w-heavy
depth       --elev-flat --elev-ring --elev-pop --elev-overlay --elev-toast
size        --control-h-sm --control-h --control-h-lg --hit-min
motion      --t-press --t-fade --t-panel --t-sheet
            --ease-out --ease-in-out --ease-spring
            --focus-width --focus-offset
```

The palette names are the original ones, so an unmigrated stylesheet that reads
`var(--ink-2)` still resolves. The `--bg*` / `--fg*` / `--line*` aliases exist so
new code reads by role instead of by colour name.

---

## 7. Contrast appendix (measured, WCAG 2.1 ratio)

| Pair | Day | Night |
| --- | --- | --- |
| `--ink` on `--paper` | 15.44 | 15.19 |
| `--ink-2` on `--paper` | 8.73 | 9.90 |
| `--ink-3` on `--paper` | 5.45 | 6.42 |
| `--ink-3` on `--paper-2` | 4.99 | 5.98 |
| `--accent-ink` on `--paper` | 5.50 | 7.36 |
| `--teal` on `--paper` | 5.00 | 8.08 |
| `--ink` on `--hl` | 12.93 | 12.35 |
| `--accent` on `--paper` (graphic, ≥3:1) | 3.49 | 4.80 |
| `--on-accent` on `--accent` (not text-safe) | **3.73** | **3.73** |
| `--on-accent` on `--accent-fill` | 5.88 | 5.60 |
| `--rule` on `--paper` (decorative) | 1.54 | 1.50 |

Every text pair clears 4.5:1. The one number that does not — `--on-accent` on
`--accent` — is why solid accent buttons use `--accent-fill`.

---

## 8. Not included

- **No page layout was redesigned.** This is the foundation layer only. The app
  shell, the console tables, the landing page sections and the badge keep their
  current structure; they inherit the new scale when they link it.
- **`web/picker/picker.css` is untouched.** It is an independent embed with its
  own shadow root constraints.
- **`web/shared/views.css`, `content.css` and `docs.css` keep their selectors**
  but now take their spacing, radii and border weights from the foundation
  tokens; the same pass covers `ui.css` and `site.css` in `web/shared`.
- No build step, no preprocessor. The files are plain CSS with custom properties,
  and because this folder sits under `web/shared/` they are picked up by the
  existing `//go:embed app console shared site` with no build-tag or embed edit.

## 9. Fonts

Allo (Roman + Oblique) and Geist Mono ship under the SIL Open Font Licence; the
verbatim licences are in `web/shared/fonts/Allo-OFL.txt` and
`web/shared/fonts/GeistMono-OFL.txt`. Keep them beside the files if you
redistribute. This layer adds no font copies of its own — `tokens.css` points at
the faces the app already serves at `/ui/fonts/`.
