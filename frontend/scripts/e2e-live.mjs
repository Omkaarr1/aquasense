// E2E: fetch live analysis from the running server and run the real
// zone-extraction + fluvial-threat logic on the payload. Also verifies the
// chart's data source: timeline.max_depth must equal the depth-map max at
// every reportable horizon.
const BASE = 'http://localhost:18099'
const assert = (await import('node:assert')).strict

const { extractDangerZones, fluvialThreatZones } = await import(
  '../src/lib/dangerZones.ts'
)

async function analyze(name, lat, lon) {
  const res = await fetch(`${BASE}/api/analyze?lat=${lat}&lon=${lon}&name=${name}`)
  assert.equal(res.status, 200, `${name}: HTTP ${res.status}`)
  return res.json()
}

const displayed = (zones) =>
  zones.filter((z) => z.maxDepth >= 0.15 && z.areaHa >= 0.5).slice(0, 80)

// --- Case 1: Gorakhpur — fluvial (river-driven, no rain) ---
const g = await analyze('Gorakhpur', 26.7606, 83.3732)
console.log(`Gorakhpur: mechanism=${g.mechanism} util=${g.river.capacity_utilization.toFixed(2)} peakQ=${Math.round(g.river.peak_forecast_q_m3s)} rain3h=${g.weather.rain_next_3h_mm}`)
assert.ok(['fluvial', 'compound'].includes(g.mechanism), 'expected river-driven mechanism')
assert.ok(g.river.capacity_utilization >= 0.8, 'utilization must cross threat threshold')
const ft = fluvialThreatZones(g.terrain.low_point, g.terrain.grid, g.river.capacity_utilization)
assert.ok(ft.length >= 1, 'fluvial scan must produce exposure areas')
console.log(`  -> ${ft.length} riverine exposure areas: ${ft.map((f) => `(${f.lat.toFixed(4)},${f.lon.toFixed(4)}) r=${(f.radiusM / 1000).toFixed(1)}km`).join(' | ')}`)

// --- Case 2: Bangkok — active rain (pluvial) ---
const b = await analyze('Bangkok', 13.7563, 100.5018)
console.log(`Bangkok: rain3h=${b.weather.rain_next_3h_mm}mm rain24fc=${b.weather.rain_forecast_total_mm}mm`)
let sawZones = false
// Plausibility bound: pluvial storage cap (~0.35m) + fluvial surge layer
// (1.2 m per unit of bankfull exceedance) + margin.
const bound = 0.4 + 1.25 * Math.max(0, b.river.capacity_utilization - 1)
for (const dm of b.depth_maps) {
  const all = extractDangerZones(dm.depth, b.terrain.grid)
  const shown = displayed(all)
  const mx = Math.max(...dm.depth.flat())
  if (shown.length) sawZones = true
  console.log(`  +${dm.horizon_hours}h: max=${mx.toFixed(2)}m zones_all=${all.length} zones_shown=${shown.length}`)
  assert.ok(mx <= bound, `max depth must be physically plausible (${bound.toFixed(2)}m bound incl. river), got ${mx}m`)
}
assert.ok(sawZones, 'expected displayed danger zones at some horizon (active rain)')
assert.ok(Math.max(...b.depth_maps.at(-1).depth.flat()) >= 0.15, '+24h must reach flood threshold')

// --- Chart accuracy: timeline.max_depth === depth-map max at shared horizons ---
const dmByH = Object.fromEntries(b.depth_maps.map((d) => [d.horizon_hours, d]))
for (const t of b.timeline) {
  const dm = dmByH[t.horizon_hours]
  if (!dm) continue
  const mapMax = Math.max(...dm.depth.flat())
  assert.ok(
    Math.abs(mapMax - t.max_depth) < 1e-9,
    `chart data mismatch at +${t.horizon_hours}h: timeline=${t.max_depth} map=${mapMax}`,
  )
}
console.log('chart accuracy: timeline.max_depth matches depth maps at all reportable horizons')

// --- Gorakhpur chart consistency too ---
for (const t of g.timeline) {
  const dm = g.depth_maps.find((d) => d.horizon_hours === t.horizon_hours)
  if (!dm) continue
  assert.ok(Math.abs(Math.max(...dm.depth.flat()) - t.max_depth) < 1e-9)
}

console.log('E2E: all assertions passed')
