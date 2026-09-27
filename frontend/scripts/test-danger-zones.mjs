// Unit test for danger-zone extraction (pure TS, runs on Node 24 type stripping).
import assert from 'node:assert/strict'
import { extractDangerZones, zoneTooltip, SEVERITY_STYLE } from '../src/lib/dangerZones.ts'

// 6x6 grid, 100 m cells: one 3-cell blob in the top-left (deep), one
// single-cell blob bottom-right (shallow), one diagonal pair (connected
// via 8-connectivity) center-right.
const depth = [
  [0.00, 0.40, 0.35, 0.00, 0.00, 0.00],
  [0.00, 0.30, 0.00, 0.00, 0.00, 0.00],
  [0.00, 0.00, 0.00, 0.00, 0.08, 0.00],
  [0.00, 0.00, 0.00, 0.00, 0.00, 0.10],
  [0.00, 0.00, 0.00, 0.00, 0.00, 0.00],
  [0.00, 0.00, 0.00, 0.20, 0.00, 0.00],
]
const grid = { lat_min: 19.0, lat_max: 19.05, lon_min: 72.8, lon_max: 72.85, cell_meters: 100 }

const zones = extractDangerZones(depth, grid)

assert.equal(zones.length, 3, `expected 3 zones, got ${zones.length}`)

// Sorted by max depth: the deep blob first, then the 0.2 puddle, then the diagonal pair.
const [deep, puddle, shallowDiag] = zones

// Deep blob: centroid near (0.33, 1.33), max 0.40 -> 'high' severity (0.3-0.6).
assert.equal(deep.maxDepth, 0.4)
assert.equal(deep.severity, 'high')
assert.equal(deep.areaHa, 3 * 100 * 100 / 1e4, '3 cells of 100 m = 3 ha')
// radius must cover every member + half-cell: max dist ~0.745 cells -> ~124.5 m.
assert.ok(deep.radiusM > 120 && deep.radiusM < 125.5, `radius ${deep.radiusM}`)
// grid (cr=1/3,cc=4/3): lat = 19.05 - (5/6)*dLat, lon = 72.8 + (11/6)*dLon
assert.ok(Math.abs(deep.lat - (19.05 - (5 / 6) * 0.05 / 6)) < 1e-12)
assert.ok(Math.abs(deep.lon - (72.8 + (11 / 6) * 0.05 / 6)) < 1e-12)

// Diagonal pair merges into one zone (8-connectivity), watch severity.
assert.equal(shallowDiag.severity, 'watch')
assert.ok(shallowDiag.areaHa >= 2, 'two cells -> >= 2 ha')

// Single shallow cell at 0.20 -> 'elevated' (0.15-0.30 flood band).
assert.equal(puddle.severity, 'elevated')
assert.equal(puddle.radiusM, 100, 'single cell -> one-cell radius')

// Empty / dry input -> no zones, no crash.
assert.deepEqual(extractDangerZones([[0, 0], [0, 0]], { ...grid, cell_meters: 50 }), [])
assert.deepEqual(extractDangerZones([], grid), [])

// Tooltip formatting.
const tip = zoneTooltip(deep, 3)
assert.equal(tip, '+3h · High · max 40 cm · 3.0 ha', `unexpected tooltip: ${tip}`)
assert.ok(SEVERITY_STYLE.severe.color !== SEVERITY_STYLE.high.color)

console.log('danger-zones: all assertions passed')
console.log(' sample zones:', zones.map((z) => `${z.severity}@(${z.lat.toFixed(4)},${z.lon.toFixed(4)}) r=${z.radiusM.toFixed(0)}m d=${z.maxDepth}m`).join(' | '))

// fluvialThreatZones: multi-area terrain scan.
const { fluvialThreatZones } = await import('../src/lib/dangerZones.ts')
const lp = [
  [0.9, 0.8, 0,    0,   0],
  [0.7, 0.6, 0,    0,   0],
  [0,   0,   0,    0,   0],
  [0,   0,   0.5,  0.6, 0],
  [0,   0,   0,    0.4, 0],
]
const fgrid = { lat_min: 0, lat_max: 0.05, lon_min: 0, lon_max: 0.05, cell_meters: 100 }
const zones2 = fluvialThreatZones(lp, fgrid, 2.0)
assert.equal(zones2.length, 2, 'two distinct depression clusters, got ' + zones2.length)
assert.ok(zones2[0].radiusM > 200 && zones2[0].radiusM <= 2783, `surge-widened radius ${zones2[0].radiusM} within half grid span`)
// Below the utilization gate -> no scan results.
assert.deepEqual(fluvialThreatZones(lp, fgrid, 0.5), [])
console.log('fluvial multi-area scan: all assertions passed')
