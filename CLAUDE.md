# CLAUDE.md — TaleSpire map generator from natural language

Guidance for Claude Code (and humans) working in this repository. Read this
first. It summarises the project brief and records the concrete decisions taken
so far.

## Vision

Describe a scene in plain French (e.g. *"une cour de château en ruines, avec une
mare au centre et des arbres morts autour, un chemin qui monte vers des vestiges
au nord"*) and get a **coherent** TaleSpire map, with a 2D visual round-trip
before the final export into the game.

The highest ambition level is the target: the model reasons about the **whole
map layout like a level designer**, not merely picking parameters inside one
existing biome.

## Core rule: one biome per map (coherence over collage)

A map has **one dominant biome**, fixed once for the whole map (e.g.
`temperate_forest`). This is a hard rule everywhere in the project — the goal is
coherent scenes, not collages of unrelated biomes touching each other.

**Zones never change the biome.** Within the single map biome, a zone only
modulates:
- **prop density** (more/fewer trees, stones, …) via `density_overrides`;
- **the relief used** (`water`, `base_ground`, `ground`, `mountain`, or a new
  relief such as `ruins`) via an optional `relief_override`;
- **explicit points of interest** placed deterministically (altar, columns, …).

If a description needs something the chosen biome does not have yet (e.g. ruins
in a temperate forest), the correct response is to **add a new relief entry to
that biome in `configs/biomes.json`** (with building blocks and props coherent
with the rest of the biome) — *not* to borrow another existing biome for that
zone. The `ruins` relief on `temperate_forest` is the worked example.

## What we reuse from taleslab, what we go beyond

Base inspiration: [johnfercher/taleslab](https://github.com/johnfercher/taleslab),
a Go procedural map generator for TaleSpire. We import it as a **Go module
dependency** (`github.com/johnfercher/taleslab`) rather than forking, and build
our own layer on top of its exported pieces.

Reused as-is:
- Biome/prop catalogues (`configs/biomes.json`, `configs/props.json`) and the
  repositories that load them (`taleslabrepositories`).
- Terrain/relief entities and the height-noise, mountain, river, canyon, slicer
  algorithms (`pkg/shared/grid`).
- The TaleSpire encoder (`talescoder`).

What taleslab does **not** do, and is the real subject of this project:
- No natural-language layer — everything is hand-filled Go structs.
- No **modulation within a biome**. A `MapGeneration` applies a single relief
  system uniformly (height noise decides `ground`/`mountain`/`water`); it cannot
  express "this region is paved courtyard, that region is ruins, that one is a
  pond" as deliberate, placed zones inside one coherent biome.
- No **precise placement** of individual elements ("an altar at the centre of
  the ruins"). All prop placement is weighted-random.

## Pipeline (8 steps)

1. **NL → IR**: a Claude API call turns the free description into an intermediate
   JSON (see step 2). The model picks one biome and reasons about
   zones/relations/POIs, not tiles.
2. **IR (level-design intermediate representation)**: engine-independent JSON
   pivot. One **biome at the map level**; zones with approximate anchor, relative
   size, elevation, optional `relief_override`, density overrides, and explicit
   points of interest; plus connections.
3. **Deterministic spatial resolution (IR → zone mask)**: a classic geometric
   algorithm (weighted Voronoi now, relaxation later) turns approximate anchors
   + relative sizes into an exact per-tile zone mask. The LLM never computes a
   60×60 grid.
4. **Per-zone content generation**: for each tile, generate ground + props using
   the **map's single biome**, the tile's resolved relief (`relief_override` or
   the height-derived relief) and the zone's density overrides, reusing
   taleslab's catalogues. Explicit POIs are placed deterministically on top.
5. **Zone stitching / transitions**: smooth prop **density and height** across a
   few tiles at zone borders. Because every zone shares one biome, this is a
   simple intra-biome smoothing — *not* a fusion of two generation systems.
   Implemented in Phase 3 (`spatial.Transitions` + `generator.smoothHeights` and
   density blending).
6. **2D preview**: top-down image (colour per biome, height shading, POI markers)
   generated before any TaleSpire export. Enables the fast iteration loop.
7. **TaleSpire export**: encode the slab to the base64 blob via `talescoder`;
   slice into ≤30 kB slabs for large maps (Phase 5).
8. **Conversational iteration**: each follow-up ("move the pond further south")
   is a targeted edit of the in-memory IR, re-running only affected zones — not
   a full regeneration.

## Stack

- **Go** for the whole engine (reuses taleslab's algorithms; avoids reimplementing
  them). Single Go service, HTTP API later, Anthropic Go SDK for Claude calls.
- Frontend stays simple (HTML/JS) — the complexity is in generation.

## Phases

- **Phase 1 — foundation (DONE).** Import taleslab, write per-zone generation
  within one biome (relief/density modulation bounded to each zone's perimeter),
  validate two distinct zones of the same biome side by side (no careful
  transition yet).
- **Phase 2 — IR + NL (DONE, this is where we are).** IR schema finalised; a
  Claude API call (`internal/nl`) turns a French description into valid IR with
  strict schema + biome/relief validation and retry (invalid output is fed back
  to the model). `cmd/describe` runs description → IR → map end to end. Evaluated
  on ~10 varied descriptions via a live test gated on `ANTHROPIC_API_KEY`.
- **Phase 3 — spatial resolution + stitching (DONE).** Weighted-Voronoi placement
  plus: (1) border **stitching** — smooths height and prop density across a band
  at zone borders (`spatial.Transitions`, `generator.smoothHeights`); the seam
  cliff on `testdata/transition.json` drops from 5 to 3 blocks at half-width 3.
  (2) **Nested zones** — a zone swallowed by a larger one (the pond at the
  courtyard centre) is re-stamped as a disc (`spatial.stampNestedZones`,
  `testdata/nested.json`). (3) **Connection carving** — `connections` become
  bare, leveled corridors that ramp in height between zones (`spatial.BuildPaths`,
  `generator.carvePaths`).
- **Phase 4 — UI + iteration loop (DONE, this is where we are).** A Go HTTP
  server (`internal/server`, `cmd/server`) serves a single-page web UI: describe
  a scene, see the 2D preview, adjust it conversationally, copy the TaleSpire
  code. The IR is kept **in memory per session**, so a follow-up ("move the pond
  south") is `nl.Adjust` — a targeted edit of the current IR — not a fresh
  generation. The server drives the exact same pipeline as the CLIs.
- **Phase 5 — export + polish (DONE, this is where we are).** `talescoder`
  integration is end-to-end (all outputs round-trip through the real decoder in
  tests). TaleSpire's real limit is **~30 kB per slab** (a bigger slab pastes but
  fails on save / board switch — [FAQ](https://talespire.com/faq)), so the
  generator can **slice** a map into a grid of local-origin slabs
  (`SetSliceSize`, `-slice`), and warns when a single slab exceeds the limit.
  Remaining is manual: importing a generated code into an actual TaleSpire client
  (cannot be automated here).

## Current implementation (Phases 1–2)

```
cmd/generate/         CLI: IR JSON -> TaleSpire code (+ PNG preview)
cmd/describe/         CLI: NL description -> IR (-> optional code + preview)
cmd/server/           HTTP server for the web UI
cmd/web/              the same API compiled to WebAssembly, for the public website
cmd/import-index/     TaleSpire pack index.json -> configs/assets.json (full catalogue)
web/                  the browser bridge (cartographe.js) and response headers
e2e/                  browser checks on the built website (node e2e/run.js)
internal/ir/          IR types, strict JSON parsing & validation
internal/spatial/     zone mask (Voronoi + nesting), transitions, path carving
internal/generator/   zone-aware slab generation, stitching, paths, mapper
internal/preview/     top-down 2D PNG renderer
internal/nl/          NL -> IR: Claude call, prompt, catalogue, validate+retry, Adjust
internal/server/      HTTP API + embedded single-page UI, in-memory sessions
internal/catalogs/    biome/prop catalogues parsed from bytes (no filesystem); full catalogue + themes
configs/              biomes.json, props.json (from taleslab, extended); assets.json (full
                      catalogue, generated); themes.json (scene themes); taleweaver/ (pack indexes)
docs/specs/           delegable specs (lot 1: full catalogue and scene themes)
docs/review-*.md      project reviews; the latest holds the improvement plan
testdata/             castle.json, twozones.json, transition.json, nested.json, descriptions.txt
```

Run it:

```
# Phase 1: IR -> map
go run ./cmd/generate -input testdata/castle.json -out out/castle.txt -preview out/castle.png

# Phase 2: description -> map (needs ANTHROPIC_API_KEY)
go run ./cmd/describe -description "une clairière au bord d'un étang" -code out/x.txt -preview out/x.png

go test ./...                                   # offline; live NL eval skips without a key
ANTHROPIC_API_KEY=... go test ./internal/nl/    # runs the ~10-description eval

# Phase 4: web UI (describe, preview, adjust, export) at http://localhost:8080
ANTHROPIC_API_KEY=... go run ./cmd/server
```

### Key design decisions & notes

- **taleslab as a dependency, not a fork.** We reimplement only the slice-fill
  orchestration (`internal/generator`) to be zone-aware, reusing taleslab's
  repositories, entities, grid functions and encoder. The seam is a per-tile
  **relief** lookup from the mask (within the map's single biome) instead of
  taleslab's uniform height-derived relief.
- **`relief_override` precedence.** A zone's `relief_override` wins for the
  *material* (which relief/blocks/props a tile uses); elevation still controls
  *height*. A deep depression becomes water only when the zone does not override
  the relief (see `shapeTerrain`). `relief_override` is validated against the
  map biome's reliefs at generation time — an unknown relief fails loudly.
- **Deterministic output.** taleslab's `TaleSpireSlabFromSlab` groups assets via
  Go map iteration (random order → non-reproducible base64). We use our own
  `taleSpireSlabFromSlab` (first-seen order) so a given seed yields identical
  output — important for caching and the iteration loop.
- **Nested zones via disc stamping (Phase 3).** Pure Voronoi swallows a small
  zone centred on a larger one. After the Voronoi pass, `stampNestedZones` finds
  any zone whose area is far below its normalized fair share (the swallow signal)
  and re-stamps it as a disc sized from that share, largest first. So a pond can
  sit at the exact centre of a courtyard (`testdata/nested.json`, `castle.json`).
- **New reliefs, not borrowed biomes.** Needs unmet by the biome (ruins, paving,
  …) are added as reliefs to that biome in `configs/biomes.json`. `ruins` was
  added to `temperate_forest` (broken-stone floor blocks + wall/skull props);
  its floor is gravel (`gravel_small`, "Gravel 1x1") and cave rock, no longer
  half lava ashes (`TestRuinsStandOnGravelNotAshes`).
- **POI vocabulary is bridged.** The asset catalogue is fixed and small, so
  descriptive POI names ("broken_pillar", "altar") are mapped to real prop ids
  via `internal/generator/aliases.go`. Unknown props become warnings, never
  silent drops.
- **NL layer is provider-abstracted and validated (Phase 2).** `internal/nl`
  splits the model call (`Completer` interface; `AnthropicCompleter` is the only
  implementation) from the validate-and-retry loop, so the loop is unit-tested
  offline with a fake completer. The model gets the one-biome rule, the JSON
  schema, and a **catalogue** (each biome's real relief keys + the POI
  vocabulary) in a cache-marked system prompt. Output is parsed with `ir.Parse`
  and checked for biome/relief coherence; on any failure the exact error is fed
  back and the model retries (default 2 extra attempts). No structured-output
  schema — the IR's union/​map fields don't fit JSON-schema constraints, and
  validate+retry is what the brief asks for. Default model `claude-opus-4-8`
  with adaptive thinking.
- **Slicing for TaleSpire's ~30 kB limit (Phase 5).** A slab over ~30 kB pastes
  but fails on save / board switch. `Generate` always produces the whole-map
  `Code`; with `SetSliceSize(n)` it also returns a grid of slabs of ≤ n tiles per
  side (`Result.Slices`, `Result.SliceSize`), each rebased to its own local
  origin so they paste adjacent. Coordinates deferred as `placement`s make this
  a pure re-bucketing — single-slab output is byte-identical whether or not
  slicing is enabled. **Slicing is automatic by default** (`-slice 0`, the
  website and desktop app alike): only when the whole map is over the limit, at
  the largest size whose every slab stays under 27 kB (a margin, since the
  limit is only "about 30 kB"), shrinking by quarters from an even-spread guess,
  and spreading tiles evenly between slices (`evenSlice`: 160 tiles → 3 × 54,
  not 76 + 76 + an 8-tile sliver). A 200×200 map comes out as 3×3 slabs of 67
  tiles, all under 22 kB. Only a slice still too dense at the 8-tile floor (a
  big building) is reported as a warning.
- **Pasting a sliced map is a checklist laid out like the cut.** The pieces are
  tiles in a grid with the cut's own columns, right under the map in its
  column (aligned with its edges), each tagged "Morceau N" like the labels on
  the preview, with its size, a Copier button and a "Collé" tick; the sidebar
  keeps the explanation, concrete placement steps (paste piece 1 anywhere, then
  each next one edge to edge as on the preview, unrotated) and the progress. Copying marks a piece "copié" (the app
  cannot know it was pasted); only the visitor's tick counts it as pasted and
  moves the highlight to the next piece, in the list and on the preview. Ticks
  persist per map (`state.pieces`, keyed by an FNV hash of the code) and the
  list closes on a "carte complète" message.

### Phase 4 web UI & iteration notes

- **Same pipeline, driven over HTTP.** `internal/server` wires the existing
  generator/spatial/preview/nl packages; no generation logic lives in the server.
  `/api/describe` (NL → IR), `/api/adjust` (edit the session IR), `/api/generate`
  (accept an edited IR directly, no LLM), `/api/preview` (PNG). The single-page
  UI is embedded via `go:embed` — one binary, no external assets.
- **In-memory sessions = the iteration loop.** Each session holds the current
  IR. An adjustment ("move the pond south") calls `nl.Adjust`, which hands the
  model the current IR + the instruction and asks for the full updated IR,
  validated by the same validate+retry loop. Regeneration is cheap (ms), so the
  brief's "re-run only affected zones" is unnecessary for compute; the value of
  keeping the IR is that edits are *relative to the current map*, not a fresh
  description. The `/api/generate` path also lets the UI apply hand-edited IR.
- **Keyless prompt is interactive (v1.03).** `nl.BuildPrompt` (the "Générer le
  prompt" button) opens with a `# Before anything else: ask 3 clarifying questions`
  section (density/mood, focal point, circulation) and a relaxed output contract:
  the assistant asks the three questions and waits before emitting JSON (or skips
  if told to). This is added only in the interactive prompt — `systemPrompt(false)`
  used by the automated `/api/describe` path stays single-shot JSON, since its
  reply must satisfy the validate/retry loop. `nl.PromptVersion` carries the
  wording revision and is printed at the top of the generated prompt. Since
  v1.04 a zone's `description` is asked for as a short label the GM reads, in
  the description's language with its accents and no technical terms ("Mare au
  centre de la cour", not "pond (zone imbriquee)"), since the UI shows it.
- **The paste-back reads the AI's whole reply.** Visitors paste ChatGPT's answer
  as-is (French prose, a ```json fence). `/api/generate` therefore also takes
  `{"text": ...}` and extracts the object with `nl.ExtractJSON`, the same reader
  the automated path uses. Rejections carry a `kind` (`no_json`, `bad_json`,
  `invalid_map`) that the UI turns into French guidance, including a ready-made
  correction message to send back to the AI; the Go error stays as the detail.
- **The map is the hero (UI redesign after the Impeccable critique, 22/40).**
  `PRODUCT.md` is the design brief (register: product; French-first GMs;
  "cartographer's workshop"; not generic AI SaaS, not cheesy fantasy, not a dev
  tool). Step 2 shows one "Copier le prompt" action and folds the English prompt
  away; step 4 frames the preview as a survey sheet (rulers, grid, north arrow,
  numbered zone markers) with a legend that `preview.Legend` derives from the
  exact colours drawn, so the key cannot drift from the image. Cinzel is kept
  for the brand and the map's cartouche only. The flow survives reloads and app
  switches (`sessionStorage`) and the browser Back button (`history` per step).
  `.impeccable/critique/` keeps the critique snapshots and their scores.
- **The preview shows what the slab contains.** Every placed point of interest
  is drawn, scattered ones included (`HeightField.POIs`), as a light pin with a
  dark ring (value and shape, not hue); ruins carry a masonry texture and paths
  (`base_ground`) a muted sand with a gravel grain, since height shading brings
  stone colours together (a saturated sand read as a bright bar across the map). The
  scatter is drawn too (`HeightField.PropAt`, one prop per tile): trees as dark
  canopies wider than their tile (trees are never side by side, so they are
  painted after all the ground), rocks as light stones with a shadow, bushes and
  flowers as small dots; underwater "vegetation" is coral and counts as a
  detail. A dense wood and a clearing therefore look different
  (`TestDenseWoodLooksDifferentFromClearing`). Water ripples and rock hatching
  mean no terrain relies on hue alone. The legend counts what it shows and the
  zone-border tint is listed; the UI turns those counts into the map's alt
  text. Zones are
  numbered by the UI at `Mask.LabelPoints` (returned as `labels`): the tile
  nearest each anchor at least 4 tiles inside the zone, so a courtyard is not
  numbered in its pond. CLIs keep the old dark anchor squares
  (`preview.Options.MarkAnchors`). Sliced maps draw their piece boundaries and
  numbers over the preview, matching the copy buttons.
- **Retouching stays plain language.** Step 4's "Retoucher la carte" turns a
  request ("déplace la mare plus au sud") into a message carrying the current IR
  for the visitor's AI, whose new reply is pasted back; with a key (desktop) it
  calls `/api/adjust` directly. Raw JSON editing is the secondary path. Step 4
  keeps one primary action, copying the code: the retouch button is a ghost
  until a request is typed, then takes the primary style.
- **The engine's first download is visible.** `web/cartographe.js` tees the
  `app.wasm` stream to count bytes and emits `cartographe:progress/ready/failed`;
  `build-web.sh` writes the uncompressed size into it (Cloudflare serves the
  14 MB engine Brotli-compressed, ~2.8 MB on the wire, so Content-Length can't
  be the total). The UI shows a progress line only if loading takes > 0.6 s.
  Preparing the prompt does not wait for it: `build-web.sh` writes the prompt's
  scene-independent head (`nl.Catalog.PromptHead`, via `cmd/web/prompthead`)
  to `prompt-head.txt`, and until the engine is ready `cartographe.js` answers
  `/api/prompt` itself by appending the same scene lines as `nl.userPrompt`.
  `TestPromptIsHeadPlusSceneLines` holds the engine to that contract and the
  browser journey checks the early prompt is identical to the engine's.
- **The landing shows a result before anything is asked.** Step 1 carries the
  castle example's real preview (`static/exemple-carte.png`, 300 px, 7.5 kB).
  The sample *is* the first of three example chips, and its caption quotes that
  chip word for word, so there is no separate "start from this" button. The
  landing grid has three areas — form, sample, more (chips, options) — so on a
  phone the result comes right after the form, before the options.
  `TestSampleMapIsCurrent` fails when it no
  longer matches what the generator draws; after a deliberate preview change,
  run `go test ./internal/server -run TestSampleMapIsCurrent -update`.
- **Motion and touch follow Emil Kowalski's rules (`emil-design-eng` review).**
  Buttons and chips scale to 0.97 on press (160 ms ease-out). Hover styles live
  under `(hover:hover) and (pointer:fine)`, so a tapped chip doesn't stay lit
  on a phone, and the browser's tap highlight is off. Fields are 16 px under
  `pointer:coarse`, because iPhone Safari zooms into anything smaller. A step,
  an error or a redrawn map fades in via `@starting-style` (opacity, plus a
  6 px rise for steps). Movement is dropped under reduced motion; fades stay.
  Changing steps scrolls to the top instantly: the content has already
  changed, and Ctrl+Enter triggers it too. `busy()` and `flash()` hold a
  button's width while its label changes. In Playwright, take full-page
  screenshots after touch checks: a full-page screenshot drops the touch
  emulation.
- **Runs without a key.** With no Anthropic credential the server still serves
  the UI and the `/api/generate` (paste/edit IR) path; `/api/describe` and
  `/api/adjust` return 503 with a clear message.
- **Desktop app packaging.** `cmd/server` is the double-click app: it embeds the
  UI (`go:embed`) and the asset catalogues (root `embed.go` → written to a temp
  dir at startup, so no working-directory dependency), binds `127.0.0.1` (with an
  ephemeral-port fallback), auto-opens the browser, and exposes `/api/quit`
  (wired to a graceful `http.Server.Shutdown` via `Options.OnQuit`) so the UI's
  Quit button can stop it — there is no terminal to Ctrl+C when double-clicked.
  `.env` is loaded from cwd, next to the executable, and `~/.talespire/.env` (a
  GUI app inherits no shell env). `scripts/build-{mac,windows}.sh` produce a
  `.app` bundle and a no-console `.exe`. The generation logic is untouched — this
  is packaging only.
- **Branding.** The macOS app is named "Le Cartographe, a TaleSpire Map
  Generator" (menu-bar name "Le Cartographe"), with the compass/mountains logo
  as its icon. The `.icns` is committed at `assets/icon.icns` and generated from
  `assets/logo.png` by `scripts/make-icns.py` (Pillow, no Xcode Command Line
  Tools needed); `build-mac.sh` copies it into the bundle and sets
  `CFBundleIconFile` (still builds without it). The web UI shows the emblem in
  its header (served from `internal/server/static/` via the `/static/` route);
  the full badge no longer heads the landing page, which leads with the form.
- **macOS build is host-arch by default.** `build-mac.sh` detects the host
  architecture (`uname -m`) and builds only that, so it needs nothing but the Go
  toolchain (no `lipo`/Command Line Tools). `--universal` still fuses an
  Intel+Apple-Silicon binary when `lipo` is available.

### Full TaleSpire catalogue and scene themes (lot 1, `docs/specs/lot1-catalogue-complet.md`)

- **The whole game, not taleslab's 59 assets.** `configs/taleweaver/` versions
  the two official pack indexes (Medieval Fantasy, Cyberpunk and Sci-fi) that
  TaleSpire ships under `Taleweaver/<pack-uuid>/index.json`; `cmd/import-index`
  turns them into `configs/assets.json` (2 875 non-deprecated tiles and props,
  ~1 MiB, one entry per line, sorted by slug). `TestAssetCatalogueIsCurrent`
  fails when it no longer matches the indexes (`-update` rewrites it), and
  `TestOldCatalogueIsInTheFullOne` that every props.json/biomes.json id exists.
  Only assets.json and themes.json are embedded, parsed once and shared
  (`catalogs.Embedded`, ~20 ms native, ~130 ms in the browser engine).
- **Ids and slugs.** An id is base64 of two zero bytes + the UUID in .NET byte
  order (props.json's format; a Slab layout id is the last 16 bytes). Slugs are
  the name lowercased with `_`; names shared by several assets add the folder,
  then the UUID's first four characters (99 shared names); a nameless asset is
  `asset_<uuid8>`. Themes reference assets by UUID, never by name.
- **Resolution order (RG3).** A point of interest's `prop` is a props.json id or
  an alias first (the old path, talescoder, random rotation: the golden is
  untouched), then a catalogue slug, else a warning plus `Result.UnknownProps`.
- **A catalogue object is a one-piece building.** `placeObjects` runs after the
  buildings and before the scatter: it reserves a footprint of
  `ceil(size - 0.15)` tiles per axis (fountain 2x2, wagon 2x5) whose north-west
  corner is the POI position, levels it to its highest tile, and emits a
  `slab.Layout` (the buildings' exact path), unrotated (lot 1), with the centre
  of the object's bounds at the centre of the footprint (one formula for tiles,
  whose origin is a corner, props, whose origin is their centre, and the odd
  ones) and its origin on the surface `(h+1)*50` (gravestones are meant to be
  half buried). Overlaps and off-map placements are skipped with a warning.
  Scattered objects draw from their own random source, and the scatter still
  draws its numbers on reserved tiles but does not emit there, so adding a
  fountain changes nothing outside its footprint and the ground fill next to it
  (`TestCatalogueObjectLeavesTheRestOfTheMap`). In-game validation pending.
- **Themes, not the catalogue, in the prompt.** `configs/themes.json` holds four
  curated themes (cimetiere, place_village, marais, village_abandonne; ~56
  objects with a French role); `nl.Catalog.Themes` lists them as
  `slug [w x d] role` (prompt v1.05, head 6.0 -> 9.2 kB). The keyless site gets
  them through `prompt-head.txt` like the rest of the head.
- **Unknown names go back to the AI.** With a key, `Catalog.KnownProp`
  (= `generator.KnownProp`) makes an unknown prop fail validation, so the retry
  loop corrects it. Without a key, `/api/generate` returns `unknown_props` and
  the result screen shows a ready-to-send correction message; `poi_labels`
  gives theme objects their French name in the zone list and warnings.
- **New reliefs.** `paving` on temperate_forest uses "castle floor 1x1" (one
  step tall, stackable; the CobbleStone tiles are a quarter tile and would leave
  gaps); `swamp_floor` on swamp uses `mud_small`, which *is* "Swamp floor 1x1",
  with reeds as misc. The swamp's own `ground` and `base_ground` used
  `dead_ground_small`, which is actually lava ashes; since review item B4 they
  are swamp floor too, and its `mountain` knolls a leafy jungle floor
  (`mud_with_feather_small`), so no swamp relief is paved from the lava set
  (`TestSwampStandsOnMudNotAshes`). The preview still colours reliefs, not
  materials: a swamp's `ground` is drawn green. The swamp's water carries lily pads (`offset_z`
  1, height to confirm in game). The preview draws flagstones and mud textures
  and outlines each object's footprint with its pin at the centre.
- **Size.** The engine grows from 14.1 to 15.2 MB raw (3.05 -> 3.30 MB gzip).
- **Varied scatter (review item B1).** The biomes scatter 45 more props
  taken from the catalogue (`configs/props.json`, appended): autumn and cypress
  trees, stumps, bushes, mushroom patches, roots, logs, mossy and grey rocks,
  pebbles, round cacti, snow boulders, lava spikes and a hell tree, horsetails.
  Weights are unchanged, so density and the preview stay the same; only which
  prop is drawn changes (the golden changed, the sample map did not). The swamp
  no longer borrows pines: it grows `swamp_tree` (root base, crown of branches
  and tip, stacked at steps 1, 9 and 13), `swamp_tree_bare` (base and tip) and
  `swamp_tree_trunk`. `jungle_tree_tall` stacks a base and a canopy (steps 1
  and 5). Each piece rests on the one below (offset = previous offset + its
  height in steps, `TestStackedTreesRestOnTheirTrunk`). The pieces share one
  grid position (talescoder has no sub-tile offset), so only a base whose
  trunk stands at the centre of its bounds can carry one: in game the tip set
  on `swamp_tree_base_01` stood half a tile aside, so that base only grows
  alone (`swamp_tree_trunk`) and both stacked swamp trees use
  `swamp_tree_base_02`. Validated in game (22 Nov): the jungle tree, the
  three-piece swamp tree and the bare swamp tree on base_02, every trunk
  continuous. New ids never reuse a catalogue slug, so a point of interest naming
  a catalogue object keeps its exact placement. Every `ground` relief offers
  at least ten props (`TestBiomesScatterAVariedCatalogue`). In game (15 Nov)
  the forest, swamp and jungle maps showed every new prop seated on the ground.
- **Ruined buildings (`internal/generator/ruins.go`).** The ruins relief used
  to scatter a 4.6-tile cliff (`big_stone_wall`) and boulders: ruins read as
  big rocks. Every zone whose `relief_override` is `ruins` now gets ruined
  buildings, built from rules measured on 95 community slabs
  (`docs/analyse-slabs-ruines.md`; the slabs are studied, never committed):
  rectangles of 4-8 floor tiles a side, a broken Castle Ruins floor (72 %)
  laid on top of the ground, one course of `castle_ruins_wall_01` on the inner
  half of the surrounding ring with a doorway and gaps, half the wall pieces
  sunk 1-3 steps (the jagged top line, `TestRuinWallsAreJagged`) and a few
  carrying a sunk second course, rubble stacked in the open corner squares and
  in gaps, plants where the floor is gone. Buildings cover ~40 % of the zone,
  with a free tile between two, off paths, water, objects and hand-placed
  points of interest; scattered points now pick free tiles
  (`TestRuinsLeaveThePointsOfInterest`). Exact Slab path, own random source
  (`ruinSeedSalt`). **A turned tile's position is the corner of its turned
  footprint** (measured: floor tiles turned by any quarter keep their
  position), so a wall's mirror shift is its footprint depth; walls turn by
  side, west 0, north 6, east 12, south 18 (game north = map north once
  mirrored), held by `TestRuinWallsStandOnTheirFloorsEdgeInTheGame`. The
  preview draws each wall piece to scale (legend `ruin_wall`). Between the
  buildings the ruins relief scatters rubble (`ruin_rubble_pile`,
  `ruin_rubble_rocks`, `ruin_pebbles`) instead of the cliff. Validated in
  game (22 Nov): a single ruin and a 40x40 ruined village, walls on their
  floors' edges on all four sides, jagged tops, approved by Antoine.
- **Ground in patches, not a checkerboard.** A relief listing several
  building blocks (the jungle's mud and leafy floors, the ruins' gravel and
  cave rock) drew one per tile, which read as a checkerboard in game.
  `groundPatch` now lays them in irregular patches (a jittered point per 4x4
  cell, each tile takes its nearest point's block), still weighting a block
  listed twice twice (`TestGroundGrowsInPatches`). `buildingBlock` still draws
  its random number, so the scatter is unchanged; the golden only swaps ground
  tiles. In-game validation pending.
- **Reference scenes.** `testdata/scene_place_village.json` and
  `scene_cimetiere_marais.json` place every object without a warning
  (`TestReferenceScenes`); they are what to paste in TaleSpire to validate RG4.

### Fallbacks (review of 2026-11-14, `docs/review-2026-11-14.md`)

- **AI replies are read leniently.** `/api/generate` uses `ir.ParseLenient`:
  strict `ir.Parse` first, so a valid map is returned unchanged; otherwise the
  decoded tree is repaired (decimals rounded, unknown fields dropped, French or
  capitalised biome/elevation/density words folded, sizes given as percentages,
  anchors and positions clamped into the map, positions as a pair or a word,
  missing counts, duplicate ids, an oversize map scaled down with its
  coordinates, comments and trailing commas stripped) and re-parsed strictly, so
  `Validate` stays the final gate. Catalogue-aware fallbacks then run on every
  document (`generator.Lenient()`): an unknown `relief_override` becomes the
  nearest relief of the biome or is cleared, an unknown building or a path
  between missing zones is dropped, a prop name is matched loosely, a path is
  at most 9 wide. Each change is an `ir.Repair{code, zone, field, from, to}`,
  returned as `repairs`; the UI turns the codes into French (`frenchRepair`)
  under the map, opened when something asked for is missing. No zones, an
  unknown biome and non-JSON are still errors (repairing them would be guessing
  the scene). `ir.Parse` itself stays strict (CLIs, the keyed retry loop).
  `FuzzParseLenient` holds it to "never panics, never accepts an invalid map".
- **`nl.ExtractJSON` takes the last complete map** when a reply holds several
  objects or stray braces; a truncated reply still yields the truncated span,
  so it is reported as cut off (`bad_json`), not as missing.
- **Objects at the edge are slid inside** the map rather than dropped
  (`placeObjects`); only an object larger than the map is skipped.
- **The engine recovers by itself** (`web/cartographe.js`): the download is
  retried twice; an engine that stops mid-visit is restarted (at most twice,
  never when it died while starting) and the request in flight, which races a
  "stopped" signal so it cannot hang, is asked again; failure shows "Réessayer"
  (a reload: the text is in `sessionStorage`); no WebAssembly gets its own
  message. `e2e/engine.js` stages all of it with a stand-in engine.
- **Deployments have a net.** The Website workflow publishes only if `go vet`,
  `go test ./...`, the wasm tests and the browser checks (`e2e/`, ~180 checks,
  under a minute) pass; after `wrangler deploy`, `scripts/check-site.sh`
  compares the live site with the build byte for byte and the workflow runs
  `wrangler rollback` if they differ. A manual run takes a `ref` to republish
  an earlier commit. `docs/site-web.md` has the three ways back, in French.
- **Go 1.26.11.** Go 1.24 was out of support (govulncheck: 15 standard-library
  advisories). Keep the `go` directive on a supported release.
- **North is north: positions are mirrored on the way out.** The map's y grows
  to the south, the game's Z to the north; two in-game imports showed the map
  mirrored north-south against the preview (objects otherwise seated and
  aligned as intended: RG4 holds). Everything upstream stays in map space (y
  down, like the preview); `encodeRegion` flips each position about the middle
  of its region, the whole map or one slice. An asset is flipped as a whole,
  not mirrored itself, so its row depends on where its origin sits: a tile's is
  its corner (row y -> length-1-y), a prop's its centre (point y -> length-y),
  read from the catalogue (`mirrorShift`); an exact object uses twice its
  centre offset, and a building keeps its own layout one tile in from the low
  edge of its mirrored footprint. Objects and buildings are bucketed for
  slicing by their south-west tile, so a slice never gets a negative position.
  The golden was regenerated and checked to be the exact mirror of the old one;
  `TestNorthOfTheMapIsNorthInTheGame` and
  `TestSlicesReassembleIntoTheWholeMap` hold the rule. In-game re-check pending.

### Public website (Cloudflare Workers static assets)

- **Static site, engine in the browser.** The site needs no server: `cmd/web`
  compiles the desktop app's own `internal/server` handler to WebAssembly, and
  `web/cartographe.js` overrides `window.fetch` so the unchanged UI's `/api/*`
  calls run in-process. JSON replies carrying a `preview_url` get it swapped for
  a blob URL, since the UI shows the preview through `<img src>`, which never
  goes through fetch. `scripts/build-web.sh` assembles `dist/web` — the desktop
  `index.html` with the two engine scripts injected before the UI's script.
- **Keyless by design.** The site is public: no `Interpreter` (the AI would run
  on the owner's key for every visitor) and no `OnQuit`, so `/api/config`
  reports prompt-only and the UI hides the rest. Everything else uses the
  desktop app's defaults; `TestWebMatchesDesktopOutput` holds the two to
  byte-identical codes.
- **No filesystem in the browser.** taleslab only loads catalogues from a path,
  so `internal/catalogs` parses them from bytes (held to taleslab's loaders by a
  `reflect.DeepEqual` parity test), and `generator.NewFromJSON` /
  `nl.NewCatalog` take the embedded bytes (`talespire.BiomesJSON/PropsJSON`).
  The desktop and CLI paths are untouched.
- **A panic costs one request, not the visit.** `net/http` recovers panicking
  handlers; a direct `ServeHTTP` call does not, and in the browser a panic would
  kill the engine for the rest of the session. `cmd/web`'s `call` recovers and
  answers with the server's own `{"error": …}` shape.
- **No third-party requests, and a legal notice that says so.** Fonts are
  self-hosted (`static/fonts/`, Fontsource latin subset, OFL licences alongside)
  instead of Google Fonts, which hands every visitor's IP to Google — a GDPR
  problem for a public French site. `static/mentions-legales.html` (LCEN legal
  notice, linked from the footer, served on desktop and web alike) states that
  nothing is collected or loaded from third parties;
  `TestPagesLoadOnlyTheirOwnResources` keeps that true. Adding analytics or any
  external service means updating that page.
- **Testing in the real runtime.** `cmd/web` tests run natively *and* compiled
  to wasm under Node (`GOOS=js GOARCH=wasm go test`, with `env -i`: Go's
  `wasm_exec` refuses an environment over ~12 kB). The **Website** workflow
  does both, then deploys with `wrangler deploy` when the
  `CLOUDFLARE_API_TOKEN` / `CLOUDFLARE_ACCOUNT_ID` secrets exist. Setup guide:
  `docs/site-web.md`.
- **Hosted as an assets-only Worker, not Pages.** Cloudflare's dashboard now
  labels Pages "legacy", so `wrangler.jsonc` declares an assets-only Worker
  (no script): free and unlimited on the Free plan, since no Worker code runs.
  `wrangler dev` runs the real workerd runtime locally — the Chromium journey
  passes on it. Keep the default `html_handling`: `"none"` would spare the
  legal page's one `.html` → extension-less redirect, but makes `/` a 404.

### Phase 3 stitching notes

- **Transition band via bounded BFS.** `Mask.Transitions(halfWidth)` seeds every
  seam tile (a tile adjacent to a different zone) at distance 1 and grows inward,
  staying within each tile's own zone, up to the half-width. Each in-band tile
  records the foreign zone across its nearest seam and a blend factor (0.5 at the
  seam, fading to 0 at the band edge) — so a seam tile blending 0.5 toward its
  neighbour meets the neighbour blending 0.5 back, converging to the average.
- **Height** is smoothed by averaging in-band tiles over a few passes (fresh
  buffer per pass for order-independence). Water tiles keep their height (a pond
  stays a pond) but still pull neighbours down, so a hill slopes to the water's
  edge. **Density** is blended: near a border the effective category weight lerps
  toward the neighbouring zone's weight. The **material relief stays sharp** — a
  tile is either ground or mountain; only height and density are smoothed, which
  is exactly the intra-biome model (no material fusion).
- **Off by default? No — on by default** (half-width 3), disable with
  `SetTransitionHalfWidth(0)` or `-transition 0`. Single-zone maps have no seams,
  so stitching is a no-op there (Phase 1/2 outputs are unchanged).

### Phase 3 connection & nesting notes

- **Connections carved as ramped corridors.** `spatial.BuildPaths` rasterizes
  each connection as a thick segment (its `width`, default 3) between the two
  zones' anchors, recording per tile the parameter t in [0,1] along the path.
  `generator.carvePaths` then levels each path tile to a linear height ramp
  between the two anchors' heights (endpoints snapshotted first) and sets its
  relief to bare `base_ground`; `placeProps` skips path tiles so the corridor
  stays clear. A path from a low courtyard to high ruins climbs.
- **Order of operations.** shapeTerrain → transitions + height smoothing →
  carve paths → place ground/props/POIs. Paths override the smoothed heights so
  the corridor is crisp; props are skipped on it.
- **Paths never pave water.** A path stops at the shore, so a pond stays a pond.
  It used to cross it as a dry causeway whenever it started at a container
  zone's anchor, which sits in the zone nested at its centre (a courtyard
  around its pond); such an endpoint now takes its height from a tile the zone
  owns (`Mask.LabelPoints`).

### Open risks (from the brief)

- Spatial resolution (steps 3 & 5) — DONE: stitching, nested zones, connection
  carving. Possible future work: Voronoi relaxation for rounder cells, and paths
  that route around obstacles rather than straight lines.
- IR reliability: validate the model's IR strictly server-side, retry on invalid
  — DONE (`internal/nl`).
- Claude API call count/cost per session (one initial + one per adjustment) —
  still worth watching; the system prompt is cache-marked to reduce cost.
- TaleSpire's max slab size — RESOLVED: ~30 kB per slab, slicing implemented.
  The one remaining unautomatable step is importing a code into a real client.

### Community slab import — findings, not code

Importing real player-made buildings (Tales Tavern / TalesBazaar) is implemented
by `internal/slab`, `internal/prefab` and `cmd/import-slab` (see "Community
prefab import" below). A parallel exploration (`internal/chimera`,
`internal/buildings`, `cmd/composemap`, `cmd/slabdecode`) was removed to avoid
two implementations of the same thing. What that exploration *established*
is kept below, because it was paid for in in-game trial and error; the
importer now applies the seating rule and the provenance rule.

- **The packed position layout.** TaleSpire packs each placement as a 64-bit
  little-endian blob with 18-bit fields: horizontal-A @0, vertical @18,
  horizontal-B @36, then rotation in 15° steps @54. `talescoder` v1.0.5 (latest)
  reads byte-aligned 16-bit fields instead, so one horizontal axis is 4 bits off
  and its high bits leak into "rotation". It is only accidentally right for
  grid-snapped tiles, which is why a community building's floor decoded fine but
  its offset pieces ran to impossible coordinates (0..1009 tiles). Confirmed
  against LuPro/SlabelFish and against Bouncy Rock's own `format.md`.
- **VALIDATED on a real community slab** ("Smiling Goat Inn", 318 distinct
  assets / 5449 placements): a coherent ~30×37 footprint 17 tiles tall where
  talescoder gave 1009. Two independent confirmations fell out of the same data:
  rotations decode as exactly 24 distinct steps of 15° (none off the step), and
  the horizontal axes sit on a clean 100-unit lattice.
- **Scale: 100 units per tile horizontally, 50 per step vertically** (a vertical
  step is half a tile). Settled by round-tripping the generator's own output — a
  map at height 1 encodes to 50, and a 6-tile map to 0,100,…,500 — and
  consistent with the community slab, whose floors sit 400 units (8 steps) apart.
- **Seating rule (learned the hard way, in game).** Align the building's
  **ground level** with the terrain surface — *not* its lowest piece. Builds
  often carry a cellar or footings meant to end up buried; anchoring the bottom
  shoves the whole thing into the air (the Smiling Goat Inn has 8.5 steps below
  its ground floor, and floated by exactly that). The ground level defaults well
  to the slab's busiest level, which is almost always the ground floor, but must
  be overridable per building. Since TaleSpire has no negative Z, raise the whole
  scene when the buried part needs the room, and drop the map's own ground on the
  tiles where the build digs in.
- **Sizing reality.** A whole map plus a whole building does not fit TaleSpire's
  ~30 kB slab limit — the inn alone is 39 kB — so slicing is the normal path, not
  a fallback. A building used to be kept whole inside one slice, which capped
  how small that slice could get: the inn's slice stayed at 41 kB even when
  automatic slicing fell to 8-tile pieces (30 of them). Since 23 Nov each piece
  of a building is bucketed by the tile it lands on (its mirrored row), so a
  building is cut like the rest of the map: the inn's 38x45 test map is 4
  slices under 20 kB. `TestBuildingPrecisionRotationAndSlicing` holds that the
  slices reassemble into the exact building.
- **Provenance is not optional.** Community builds carry per-creator licences
  (several are CC BY-NC). Any catalogue that ships in the repo or in the binary
  needs a licence field recorded per entry.

## Conventions

- Keep the pipeline packages thin and composable so an HTTP server (Phase 4) can
  drive the exact same code path as the CLI.
- Prefer reproducibility: thread an explicit seed, avoid Go-map iteration in any
  output path.
- Validate the IR at the boundary (`ir.Parse`) — fail loudly, never panic deep
  in generation.

### Community prefab import

`internal/slab` implements the Bouncy Rock documented v2 packed binary format,
keeping hundredth-unit coordinates, per-asset rotations and extra bits.
`internal/prefab` validates and persists portable entries. `cmd/import-slab`
adds a code to `configs/prefabs.json`, which is embedded in new builds.
The server also keeps user imports in `~/.talespire/prefabs.json`.
`buildings` is a top-level IR array of `{prefab, position:{x,y}, rotation}`;
position is the north-west corner of the reserved footprint. Only catalogue IDs
are permitted. No base64 goes into model instructions. An unknown ID fails
explicitly (the lenient reader drops it first, with a repair); since 28 Dec a
building that does not fit no longer fails the map: one crossing the edge is
slid inside when it fits, one larger than the map, on water, on another
building or past the asset budget is skipped, each with a warning the UI puts
in French (`TestBuildingThatDoesNotFitIsSlidOrSkipped`,
`TestSiteSlidesAMisplacedBuildingInside`), and `Result.Buildings` lists the
ones placed, so only those are credited. See
`docs/slab-importer.md` for the conversation workflow and physical bounds limits.

- **Seated by ground level.** Each prefab carries `ground_y` (Slab units above
  its lowest piece): the busiest level by default, overridable per building
  (`-ground`, `ground_y`). `placeBuildings` works in two passes — reserve and
  level every footprint, then emit — so it can align each ground level with
  the surface `(height+1)*50`, raise the whole scene by whole steps when a
  cellar would go below zero, and mark the tiles under buried pieces as dug
  (`HeightField.dug`); `placeGround` skips them *after* drawing their block, so
  digging leaves the RNG sequence and the rest of the map unchanged.
- **Licence before redistribution.** `prefab.CheckProvenance` requires a licence
  (plus the author for any CC "BY" licence) on every built-in entry —
  `prefab.Open` refuses built-ins without one, so `TestEmbeddedPrefabCatalogue`
  fails in CI — and `cmd/import-slab`, which writes the repository catalogue,
  enforces it too. Local imports (`~/.talespire/prefabs.json`, the desktop UI)
  are not redistributed and stay free.
- **48 community buildings ship built in (23 Nov, split 28 Dec).** Antoine
  picked 107 TalesTavern slabs; the 38 that carry a Creative Commons licence
  and decode (v2 format) went into `configs/prefabs.json`, each with its creator (read from
  its TalesTavern page: the export's author field was wrong), its page and
  its licence (BY, BY-SA, BY-NC, BY-NC-SA, and BY-NC-ND reproduced unmodified;
  the site is free and ad-free). Slabs without a licence are all rights
  reserved and are never committed, credited or not; the frigate's page shows
  no licence, so it is out too. Five automatic ground levels were wrong and
  are set by hand (`ground_y`: the Archtree 205, the church 325, settlements
  #2 and #3 300, the ruined castle 250, which then shows its hill).
  A Goldfish review (28 Dec) found that 15 of them were kits: separate floors,
  modules or variations laid side by side, which `placeBuildings` would paste
  as a row of loose pieces. Each was split by cluster (pieces 3+ empty tiles
  apart are separate structures): the "Modular Settlement" #2 to #9 became up
  to 3 whole buildings each (17 in all, ids `…_1` to `…_3`, the hand-set
  ground level carried to each part), the round tower, gate, catacombs,
  farmland, darkstone housing and fishing row kept their main structure, and
  the floors laid flat, spare parts, the "#12 Props" kit and both bridges
  (a building may not stand on water, so a bridge could never span a river)
  were dropped. `TestBuiltinBuildingsAreWhole` rejects any built-in made of
  separate structures. A local import reusing a built-in id is now ignored
  with a log line instead of stopping the desktop app at launch. The parts'
  automatic ground level (the busiest level) was a roof or an upper floor for
  six of them, which would have buried them up to 11 tiles; they are set by
  hand (300, the series' ground floor; 225 for #6 (3)), and
  `TestBuiltinGroundLevelsSitOnAFloor` (`ground_test.go`) holds every ground
  level within a tile of the building's busiest flat floor, unless set by hand
  for a listed reason (church, ruined castle, fishing row on stilts at 50,
  three settlement houses whose largest floor is upstairs).
- **Credited wherever they show.** A map's reply carries `credits` (name,
  author, licence, page) for the buildings it places, shown under the map as
  "Bâtiments de la communauté"; `mentions-legales.html` lists every built-in
  one, each on one line checked whole
  (`TestLegalNoticeCreditsEveryBuiltInBuilding`).
- **On the website too, without the import panel.** `talespire.BuiltinPrefabs`
  opens the built-ins read-only; the web engine and `cmd/web/prompthead` hand
  it to the generator and the prompt catalogue but not to the server as an
  import target, so `prefabs_enabled` stays false there. The prompt (v1.06)
  lists the buildings compactly, `id [w x l] name: what it is`, and tells the
  AI to use them generously when they fit (head 9.2 -> 14.8 kB; engine 16.8 MB
  raw). `TestSitePlacesACommunityBuildingWithItsCredit` holds the web path.
