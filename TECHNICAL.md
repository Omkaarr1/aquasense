# AquaSense — Technical Documentation

**Real-Time Flood Prediction and Risk Assessment System**

AquaSense answers one question: *given everything currently observed and forecast, what is the probability that a selected location experiences flooding (water depth > 15 cm) within the next 24 hours?* — and it explains **why**.

The system is a working implementation of the concept plan in [`real_time_flood_prediction_plan.md`](./real_time_flood_prediction_plan.md). This document explains how each layer of the plan was achieved in practice.

---

## 1. Core Design Principle

The architecture enforces a strict separation between **physical prediction** and **decision-making**:

```
REAL-WORLD CONDITIONS
        |
        v
DATA COLLECTION  ............ Open-Meteo, GloFAS, Terrarium, Esri imagery
        |
        v
ENVIRONMENTAL STATE ......... observed rain, soil moisture, river discharge
        |
        v
PHYSICAL MODEL .............. terrain analysis + hourly hydrology simulation
        |                     (rainfall -> runoff -> routing -> inundation)
        v
DERIVED RISK FEATURES ....... compact FloodState (~30 numbers)
        |
        v
JEV DECISION MODEL .......... iterative multi-round reasoning (typesafe/jev)
        |
        v
CALIBRATED PROBABILITY ..... logistic recalibration (optional, from cmd/eval)
        |
        v
FLOOD MAP + ALERT + EXPLANATION
```

> **Jev never computes the physics of water movement.** Rainfall-to-runoff conversion, terrain flow, accumulation and inundation are pure mathematics in Go. Jev receives a compact derived state and makes the higher-level decision — probability, severity, mechanism, urgency, confidence — and its answers are authoritative over the physical model's own estimates.

---

## 2. System Architecture

```
┌─────────────────────────────── Go backend (port :8080) ───────────────────────────────┐
│                                                                                       │
│  cmd/server ──► config ──► analysis.Service ──► api.Server ──► embedded React SPA      │
│                                │                                                      │
│         ┌──────────────────────┼───────────────────────────┐                          │
│         v                      v                           v                          │
│   weather clients        terrain.Fetcher             jev.Client                       │
│   (6 parallel fetches)   (Terrarium PNG)      (Command Code System One)                │
│         │                      │                           │                          │
│         v                      v                           v                          │
│   landcover.Client       terrain.Analyze             iterative loop R1..R4             │
│   (Esri imagery, HSV)    (D8, flow accum)                   │                          │
│         │                      │                           │                          │
│         └──────────┬───────────┘                           │                          │
│                    v                                       v                          │
│              hydro.Run (hourly simulation)          JEV answers                          │
│                    │                                       │                          │
│                    └───────────────┬───────────────────────┘                          │
│                                    v                                                  │
│                          analysis.Result (JSON) ──► /api/analyze                      │
└───────────────────────────────────────────────────────────────────────────────────────┘
                                        │
                                        v
┌────────────────────────── React + TypeScript frontend ────────────────────────────────┐
│  SearchBox (geocode) ─► App state machine ─► console, all on one time cursor:         │
│  Verdict (dial)   Flood map (MapLibre GL, 3D)   Time dock (scrubbable chart)           │
│  01 Drivers  02 Rain & ground  03 River  04 Terrain section  05 JEV chain  06 Data    │
└───────────────────────────────────────────────────────────────────────────────────────┘
```

**Tech stack**

| Layer | Technology |
|---|---|
| Backend | Go 1.25, standard library only (no web framework) |
| Decision model | `typesafe/jev` via Command Code Provider API "System One" |
| Frontend | React 19, TypeScript, Vite, MapLibre GL JS (charts are hand-written SVG) |
| Packaging | Single static binary (SPA embedded via `embed.FS`), 3-stage Docker build |
| External data | Open-Meteo (forecast / archive / ensemble / flood / geocoding), AWS Terrarium elevation tiles, Esri World Imagery, OpenFreeMap vector tiles (OpenStreetMap data), EOX Sentinel-2 cloudless imagery |

**Repository layout**

```
backend/
  cmd/server          entry point
  cmd/eval            offline evaluation + calibration fitting
  cmd/smoke, cmd/bench  manual test harnesses
  internal/analysis   orchestration + JEV loop/chain + ensemble blending
  internal/hydro      the physical model (rainfall->runoff->routing->inundation)
  internal/terrain    Terrarium tile fetch + D8 terrain analytics
  internal/weather    Open-Meteo + GloFAS clients
  internal/landcover  impervious-cover measurement from satellite imagery
  internal/jev        JEV System One client + question battery
  internal/eval       historical replay, Brier score, calibration fit
  internal/api        HTTP handlers + CORS + SPA serving
  web/dist           built frontend embedded in the binary
frontend/
  src/components      SummaryPanel, FloodMap, ProbabilityChart, FactorsPanel,
                      JevPanel, DataQualityPanel, SearchBox, Boot
  src/lib             api client, shared types, danger-zone clustering, map rendering
```

---

## 3. Data Collection Layer

Every analysis fans out **six fetches in parallel** (goroutines + `sync.WaitGroup`), each with a 30 s HTTP timeout so a stalled upstream cannot hang the pipeline. Each source gets a quality status (`fresh | missing`) surfaced in the UI and fed to Jev as `data_quality`.

| Source | API | What it provides | How it's used |
|---|---|---|---|
| **Rainfall forecast** | Open-Meteo forecast | 4 days of hourly precipitation, rain, showers, soil moisture (0–7 cm, 7–28 cm), ET0, weather codes; 15-minutely precipitation; `past_days=1` gives observed hours | The hourly series is split at the current local hour into *observed* (last 24 h) and *forecast* (future) — the forecast series drives the simulation |
| **Rainfall history** | Open-Meteo archive | 90 days of daily precipitation and soil moisture | Soil-saturation fallback (7-day rain proxy), trend context |
| **River discharge** | Open-Meteo flood (GloFAS) | ~92 days of historical reanalysis + 30 days of forecast discharge (mean and ensemble max) | The fluvial signal: bankfull reference (p95), utilization, spate persistence |
| **Ensemble forecast** | Open-Meteo ensemble (`icon_seamless`, 40 members) | 3 days of hourly precipitation per member | Reruns the hydrology model per member — the member spread *is* the uncertainty |
| **Terrain** | AWS Terrarium tiles (zoom 13) | RGB-encoded elevation (meters) | 96×96 elevation grid (~5 km span, ~50 m cells) centered on the location |
| **Land cover** | Esri World Imagery (zoom 17, ~1.2 m/px) | RGB satellite tiles over a ~1.2 km box | Measured impervious fraction (replaces the population proxy) |

### 3.1 River pixel selection

GloFAS grid pixels can land on tiny local drainage even inside major basins. `FloodClient.GetFlood` therefore samples **five candidate pixels** (center ± 0.15° offsets) in parallel and keeps the one with the **highest median historical discharge** — reliably finding the major river a fraction of a degree away.

### 3.2 Terrain grid construction

Terrarium encodes elevation as `(R·256² + G·256 + B) − 32768` meters. The fetcher composes a 3×3 tile mosaic (768×768 px) around the point, samples a 256-px window centered on the location, and resamples it to a 96×96 grid, recording the exact geographic bounds of every cell.

### 3.3 Impervious cover from imagery

`landcover.Client` classifies each image pixel in **HSV space**: green/yellow-green (vegetation) and blue (water) are pervious; very dark pixels (shadow) are excluded; everything else — gray rooftops, asphalt, red-tile roofs, bare soil — counts as impervious. The measured fraction (bounded to 0.05–0.85) replaces a crude population-tier proxy when imagery is available; the proxy (0.15–0.60 by population) remains the fallback, and the UI states which source was used.

---

## 4. Terrain Analysis (plan §9–11)

`terrain.Analyze` computes, per cell:

- **Slope** — steepest height difference to the 8 neighbors, divided by cell distance (diagonals ×√2).
- **D8 flow direction** — index of the steepest *descending* neighbor; −1 for sinks (depressions).
- **Flow accumulation** — cells are processed in **descending elevation order** (a simple topological order for D8), each passing its accumulated count downhill. This yields the drainage network: where runoff converges.
- **Low-point score** — how far the cell sits below the mean elevation of its surrounding ring (radius 3 cells), normalized by a 5 m reference depth, clamped to 0–1. This is the depression map: where water ponds.
- **Depression fraction** — share of cells with low-point score > 0.3 (the `terrain_risk` feature).

---

## 5. Weather & Soil Features (plan §6, §12)

- **Observed vs forecast split** — the hourly series is cut at the current local hour; `rain_24h` is what *actually fell*, the future tail is what the simulation consumes. The freshest completed hour prefers 15-minutely data.
- **Trend** — mean hourly rain in the next 12 h vs the first 12 h (>1.3× increasing, <0.7× decreasing).
- **Soil saturation** — from the freshest observed soil moisture (current forecast value or the last 3 archive days): `(sm − 0.10) / 0.30` clamped to 0.95 (wilting point → field capacity). Falls back to a 7-day rain proxy (`rain₇/100`), else 0.3.
- **Impervious fraction** — measured from imagery (§3.3) or population proxy.

---

## 6. River Features (plan §17–18)

From the GloFAS record:

- **Bankfull reference** — p95 of ~92 days of historical reanalysis discharge.
- **Utilization** — forecast ensemble-max peak ÷ p95. >1 means the river is forecast to exceed its reference level (the "154%" seen for Bangkok).
- **Exceedance probability** — share of historical days at or above the forecast peak.
- **Return period** — Weibull-style `(N+1)/rank` of the peak within the record, converted to years.
- **Spate days** — days in the last 14 above 1.3× median; persistence of high flow (slow fluvial floods).
- **Scale class** — `major_river / river / stream / local_drainage` by p95 magnitude; used to weight how much the river signal should be trusted.

---

## 7. The Hydrological Engine (plan §14–19)

`hydro.Run` executes an **hourly time-stepped simulation** over up to 72 forecast hours (24 reported), on the 96×96 grid. Per hour:

1. **Soil accounting** — saturation rises with rain, falls with ET0: `sat += (rain − et0)/capacity` (120 mm root-zone capacity).
2. **Rainfall → runoff** — infiltration capacity shrinks with wetness and urbanization:
   `infilCap = 25 mm/h · (1 − sat) · (1 − impervious)`; runoff = rain above capacity **plus** all rain on impervious surfaces.
3. **Water layer** — runoff is added as a uniform depth layer (mm → m).
4. **D8 routing** — 60% of each cell's surplus water moves downhill per hour; sinks keep water.
5. **Drainage** — up to 10 mm/h of standing water is removed per hour, but **depressions drain up to 95% slower** (strong low-point score ⇒ persistent ponding).
6. **Depression storage cap** — a cell only holds `0.05 + 0.30·lowPointScore` meters before the excess spills downhill (or dissipates at terminal sinks). Without this cap, a day of runoff funnels into a handful of cells and produces absurd multi-meter depths.
7. **Fluvial layer** — when GloFAS discharge exceeds the bankfull reference, the surge (`1.2·(Qmax/p95 − 1)`, capped 2.5 m) fills depressions quickly (`depth = target · lp²`), and recedes slowly (×0.85/h) when the stage falls. This is what makes **river-driven events visible in the depth grid even when local rain is zero**.

Snapshots of the combined depth grid (pluvial + fluvial) are stored at **+1, +3, +6, +12, +24 h** — these become the map layers. The timeline itself is hourly.

### 7.1 Per-hour probability (plan §26–27)

Each hour gets an instantaneous **hazard rate** (P flood *starts* this hour) from two logistic signals:

- **Pluvial** — max grid depth vs the 15 cm threshold, affected fraction, center-cell depth, current rain intensity.
- **Fluvial** — ensemble-max discharge vs p95, gated by three reality checks:
  1. **history** ≥ 30 days (percentile meaningful),
  2. **river significance** — log-size weight; a swing on a 1 m³/s creek is noise, on a major river it floods a basin,
  3. **wetness** — local rain (relaxed for large rivers, whose discharge already integrates upstream catchment rain),
  plus a **sustained-spate bonus** for rivers running high for two weeks.
- Soil saturation raises susceptibility multiplicatively (`×(1 + 0.5·sat)`) — never additively, which would accumulate a baseline hazard even with no rain.
- The two signals combine as independent causes: `p = 1 − (1−pluvial)(1−fluvial)`.
- **Cumulative probability** is the monotone no-event product: `cumₜ = 1 − (1−cumₜ₋₁)(1−hazardₜ)`.

### 7.2 Ensemble blending

When ensemble members are available, the model is **rerun once per member** with that member's precipitation, and the members' cumulative probabilities are averaged per hour, blended 50/50 with the deterministic run. Members that flood more/less often than the control run directly widen or narrow the probability — an honest uncertainty estimate, with no hand-tuned spread parameters.

### 7.3 Mechanism classification & factors (plan §21, §46)

- **Mechanism probabilities** — logistic scores for pluvial (intensity + saturation), flash (intensity + slope), fluvial (utilization + significance + wetness), compound (min(pluvial, fluvial) × 1.4), normalized.
- **Contributing factors** — a ranked, human-readable list (rainfall intensity/accumulation, soil saturation, surface runoff, river utilization, low-lying terrain, limited infiltration) with 0–1 weights, each with a detail sentence. Jev may re-rank these (§8.3).

---

## 8. The JEV Decision Layer (plan §23–25)

### 8.1 The contract

Jev (`typesafe/jev`) is called through the Command Code Provider API **System One** endpoint: a JSON request with a serialized `state` and a battery of **typed questions** (`noul` = probability, `choice`, `score` with criteria legends). The state is the compact `FloodState` — ~30 decision-relevant numbers (§7 outputs, river stats, terrain risk, data quality, missing inputs) — **never raw data**.

### 8.2 Iterative decision loop (`JEV_MODE=loop`, default)

Instead of a fixed chain, a policy decides each round from the answers accumulated so far:

| Round | Questions | Purpose |
|---|---|---|
| **R1** Situation assessment | rain_threat, river_threat, terrain_vulnerability, dominant_situation | What is driving the risk? |
| *(gate)* | — | A clearly benign situation (no driver, both threats < 0.3) skips the deep-dives — fewer calls for certain no-flood cases |
| **R2** Impact analysis | inundation_likelihood, severity, mechanism, timing, exposure + **meta-question** | Impact deep-dive; Jev itself picks which factor deserves a follow-up (`examine_next`) |
| **R3** Focused deep-dive | factor-specific pair (e.g. bank_overflow_likely + inundation_connectivity) | Follow-up on Jev's chosen focus |
| **R4** Synthesis | `flood_likely` re-sampled **3× and averaged** (tames LLM sampling variance), then alert_urgency, recommended_action, confidence, dominant_factor | The final decision |

Every round receives **all prior answers** and the physical model's probability timeline as context, so the conversation builds on itself. Each round degrades gracefully: a failed round is recorded (and shown in the UI) and the loop continues with whatever evidence it has.

### 8.3 Authoritative answers

When Jev is available, its answers **override** the physical model's:

- `final_probability` = Jev's averaged `flood_likely` (loop mode) or a 70/30 physical/Jev blend (chain mode);
- the physical timeline is **uniformly rescaled** so its peak matches the final probability — chart, gauge and badge always tell the same story (shape and depths preserved);
- `severity`, `mechanism` come from Jev's choices (validated against allowed values, physical thresholds as fallback);
- `dominant_factor` re-ranks the factor list (Jev can only pick among the physically grounded candidates offered);
- `confidence` maps Jev's 0–2 score to Low/Moderate/High;
- expected onset prefers the local threshold crossing, then Jev's timing answer, then the river p95 crossing.

### 8.4 Chain mode (`JEV_MODE=chain`)

A fixed 3-stage variant (situation → impact → synthesis) without the meta-question, focus rounds or re-sampling; the final probability is blended 70/30 with the physical model. Kept for comparison and as a fallback strategy.

---

## 9. Calibration & Evaluation (plan §29–32)

`cmd/eval` replays the physical model against recorded historical flood events (`internal/eval/events.csv`, embedded):

- Reconstructs event-day conditions from archive reanalysis (hourly rainfall for the event day, 90-day soil/rain history, GloFAS river signal when within the 92-day reanalysis window) — **no data leakage**: only what was available at prediction time is used (with the documented caveat that reanalysis ≈ what actually fell, so scores are an upper bound).
- Measures **Brier score**, precision/recall at the 0.5 threshold, and 5 reliability bins.
- Fits a **2-parameter logistic recalibration** `p̂ = logistic(slope·logit(p) + intercept)` by gradient descent minimizing Brier.
- The fitted `calibration.json` is loaded by the server (`CALIBRATION_PATH`) and applied to the final probability — turning the model's raw score into a statistically meaningful probability. Absent file = no-op.

---

## 10. HTTP API

| Endpoint | Description |
|---|---|
| `GET /healthz` | Liveness probe |
| `GET /api/geocode?q=…` | Place search (Open-Meteo geocoding), max 6 results |
| `GET /api/analyze?lat=&lon=&name=&country=&admin1=&population=` | Runs the full pipeline, returns the complete `analysis.Result` JSON |
| `GET /api/analysis/{id}` | Re-fetches a cached result (in-memory LRU, 128 entries) |

The result JSON contains: location, terrain (grid + flow direction + low-point map), weather features, river stats, the hourly timeline, the 5 depth maps, ensemble info, final probability, severity, mechanism (+ probabilities), expected onset, confidence, ranked factors, the full JEV stage log (requests + answers, for the transparency panel), and per-source data quality.

---

## 11. Frontend

A React 19 + TypeScript SPA (Vite), embedded into the Go binary at build time. The map is the stage and every hour-dependent view follows one shared **time cursor**.

- **Themes** — dark and light, toggled from the top bar. The first visit follows the OS preference; the choice is remembered. CSS custom properties carry almost everything; the map is re-skinned in place (same layers, other palette), and the depth ramp, contours and runoff trails have a variant per theme.

- **Landing** — boot sequence, then a hero with the search box (typeahead with ghost completion and keyboard navigation), "Use my location" (browser geolocation) and quick-picks, over an ambient runoff-particle backdrop.
- **Verdict** (left of the map) — liquid-fill probability dial coloured by severity, severity pill, a four-line brief (mechanism, onset, peak water and when, confidence) and a stacked bar of the mechanism probabilities (pluvial / fluvial / flash / compound / none).
- **Flood map** — MapLibre GL with layered rendering (§12). Lazy-loaded, so the landing view does not pay for it.
- **Time dock** — one hand-written SVG chart that doubles as the scrubber: cumulative probability area, per-hour hazard bars, deepest-water line on a second axis with the 15 cm flood threshold marked, diamonds at the depth-map snapshot horizons. Drag, click or use the arrow keys (`role="slider"`); play sweeps the window in ~10 s. Readouts beside it show probability, hazard, deepest water and flooded area at the cursor, with the local wall-clock time.
- **01 What is driving it** — contributing factors, strongest first, with weight meters.
- **02 Rain & ground** — observed and forecast rainfall, peak intensity, trend; soil-saturation and sealed-surface tanks.
- **03 River** — channel gauge of forecast peak discharge against the bankfull (1-in-2-year) reference, current/peak discharge, spate days.
- **04 Terrain section** — west–east elevation profile through the location, with the water modelled along that line at the cursor drawn as a colour strip (true-scale water would be invisible against the relief).
- **05 JEV decision chain** — every round as a stage rail with its answers; raw request/response JSON; token usage. When Jev did not run, the panel says so and shows the rounds it would have run.
- **06 Data behind this** — per-source status (live / stale / missing) with origin and detail.

Between the model's depth snapshots (+1/+3/+6/+12/+24 h) the map and section show a per-cell linear blend of the two neighbouring snapshots.

---

## 12. Flood Map Rendering

The map is MapLibre GL JS over OpenFreeMap vector tiles, drawn in a custom quiet style (night or daylight palette) so the only saturated colour is predicted water. From the bottom up:

1. **Basemap** — land, water, roads and buildings in the console palette; an optional **Sentinel-2 cloudless** imagery layer ("Satellite").
2. **Terrain** — AWS Terrarium tiles as a hillshade layer and, in 3D view, as a real terrain mesh (exaggerated in flat cities so relief still reads). The overlays below are draped over it.
3. **River exposure wash** — when river utilization ≥ 0.8, the blurred low-point map is rendered as a soft violet wash (alpha scaled by the forecast surge) with a dashed boundary, marking ground exposed to river overflow.
4. **Predicted water depth** — the depth grid at the time cursor, painted one pixel per cell and upscaled bilinearly, with a continuous depth→colour ramp (transparent < 2 cm → cyan → blue → violet → rose).
5. **Depth contours** — marching-squares isolines at the 15 cm (flood threshold), 30 cm and 60 cm bands.
6. **Runoff paths** — particles advected down the smoothed elevation gradient. They show where the terrain sends water (channels converge, basins end trails); they are not a hydrodynamic simulation.
7. **3D buildings** — extruded from the vector tiles' building heights.
8. **Domain frame** — everything outside the analysed square is dimmed and the square is outlined, so it is clear where the prediction applies.
9. **Markers** — the location beacon; **impact zones** (wet cells clustered into 8-connected components, worst first, labelled with their max depth); river-exposure anchors.

Controls: 3D/2D, Map/Satellite, per-layer toggles, and a **probe** — hover any cell for its water depth at the cursor, elevation, ground type and a depth sparkline across the snapshots; click to pin it.

---

## 13. Deployment

- **Single binary**: `go build ./cmd/server` embeds `web/dist` via `embed.FS` — no external file server needed.
- **Docker** (3-stage): Node 22 builds the frontend → Go 1.25 builds the static binary with the fresh dist → minimal Alpine runtime (non-root user, ca-certificates + tzdata only).
- **Configuration** (env or `.env`): `PORT` (8080), `CMD_API_KEY` (enables Jev), `JEV_MODE` (loop|chain), `CALIBRATION_PATH`, `FRONTEND_URL` (CORS origin).

```bash
# local dev
cd backend && go run ./cmd/server        # serves the embedded SPA on :8080
cd frontend && npm run dev               # Vite dev server proxies to the API

# production
docker build -t aquasense . && docker run -p 8080:8080 -e CMD_API_KEY=… aquasense
```

---

## 14. Verification & Testing

- Go unit tests: `terrain`, `hydro`, `jev`, `landcover`, `eval`, `analysis` (`go test ./...`).
- `cmd/smoke` — end-to-end pipeline smoke test for one location.
- `cmd/bench` — latency benchmark of the pipeline stages.
- Frontend: `tsc -b` type check + `vite build`; `oxlint` for lint.

---

## 15. Known Limitations & Future Work

- **Forecast vs reanalysis in evaluation** — replay uses reanalysis of what actually fell; scores are an upper bound (plan §32 caveat).
- **Uniform rainfall field** — the pluvial model applies the same rainfall to every cell of the ~5 km grid; radar rainfall composites would add spatial structure.
- **Drainage infrastructure** — storm drains, culverts and pumping are represented by a single lumped 10 mm/h parameter; urban drainage networks are not modeled.
- **Fluvial routing** — the surge fills depressions instantly (stage-driven); explicit flood-wave travel time along the channel would improve timing.
- **Calibration scope** — the seed events file covers documented monsoon events; probabilities become statistically meaningful only after extending the ground-truth record per region.
- **No operational authority** — outputs are model estimates, not official warnings (stated in the UI footer).
