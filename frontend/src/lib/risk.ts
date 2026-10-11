// Shared presentation helpers: severity palette, number formatting and the
// time-cursor sampling used by every panel that follows the scrubber.

import type { AnalysisResult, DepthMap, HorizonPoint } from './types'

// Colours are CSS custom properties, so they follow the light/dark theme.
export interface SeverityStyle {
  color: string
  label: string
  headline: string
}

export const SEVERITY: Record<string, SeverityStyle> = {
  none: { color: 'var(--sev-none)', label: 'No active risk', headline: 'No flood risk signalled' },
  low: { color: 'var(--sev-low)', label: 'Low risk', headline: 'Low flood risk' },
  moderate: { color: 'var(--sev-moderate)', label: 'Moderate risk', headline: 'Moderate flood risk' },
  high: { color: 'var(--sev-high)', label: 'High risk', headline: 'High flood risk' },
  critical: { color: 'var(--sev-critical)', label: 'Critical risk', headline: 'Critical flood risk' },
}

export const severityStyle = (sev: string): SeverityStyle => SEVERITY[sev] ?? SEVERITY.none

export interface MechanismStyle {
  color: string
  label: string
  blurb: string
}

export const MECHANISM: Record<string, MechanismStyle> = {
  pluvial: { color: 'var(--mech-pluvial)', label: 'Pluvial', blurb: 'Rain outpacing drainage' },
  fluvial: { color: 'var(--mech-fluvial)', label: 'Fluvial', blurb: 'River overtopping its banks' },
  flash: { color: 'var(--mech-flash)', label: 'Flash', blurb: 'Sudden, intense runoff' },
  compound: { color: 'var(--mech-compound)', label: 'Compound', blurb: 'Rain and river combined' },
  none: { color: 'var(--mech-none)', label: 'None', blurb: 'No flood mechanism active' },
}

export const MECHANISM_ORDER = ['pluvial', 'fluvial', 'flash', 'compound', 'none']

// Probability as a whole percent, without rounding real risk down to "0"
// or residual doubt up to "100".
export function fmtPct(p: number): string {
  const v = p * 100
  if (v > 0 && v < 1) return '<1'
  if (v > 99 && v < 100) return '>99'
  return String(Math.round(v))
}

export function fmtDepth(m: number): string {
  if (m < 0.005) return '0 cm'
  if (m >= 1) return `${m.toFixed(2)} m`
  return `${Math.round(m * 100)} cm`
}

export function fmtArea(km2: number): string {
  if (km2 <= 0) return '0 km²'
  if (km2 < 0.01) return `${Math.round(km2 * 100)} ha`
  return `${km2.toFixed(2)} km²`
}

export function fmtFlow(q: number): string {
  if (q >= 1000) return `${Math.round(q).toLocaleString('en-US')}`
  if (q >= 10) return q.toFixed(0)
  return q.toFixed(2)
}

export const fmtHour = (h: number): string => `+${Number.isInteger(h) ? h : h.toFixed(1)}h`

// Wall-clock time at the scrubbed horizon, in the location's own timezone.
export function clockAt(a: AnalysisResult, hour: number): string {
  const t = new Date(new Date(a.created_at).getTime() + hour * 3600_000)
  try {
    return new Intl.DateTimeFormat('en-GB', {
      weekday: 'short',
      hour: '2-digit',
      minute: '2-digit',
      timeZone: a.location.timezone || undefined,
    }).format(t)
  } catch {
    return t.toISOString().slice(11, 16)
  }
}

export function hourRange(timeline: HorizonPoint[]): [number, number] {
  if (!timeline.length) return [1, 24]
  return [timeline[0].horizon_hours, timeline[timeline.length - 1].horizon_hours]
}

// Linear sample of the hourly timeline at a fractional horizon.
export function sampleTimeline(timeline: HorizonPoint[], hour: number): HorizonPoint | null {
  if (!timeline.length) return null
  if (hour <= timeline[0].horizon_hours) return timeline[0]
  for (let i = 1; i < timeline.length; i++) {
    const b = timeline[i]
    if (hour <= b.horizon_hours) {
      const a = timeline[i - 1]
      const f = (hour - a.horizon_hours) / (b.horizon_hours - a.horizon_hours || 1)
      const mix = (x: number, y: number) => x + (y - x) * f
      return {
        horizon_hours: hour,
        probability: mix(a.probability, b.probability),
        hazard_rate: mix(a.hazard_rate ?? 0, b.hazard_rate ?? 0),
        expected_depth: mix(a.expected_depth, b.expected_depth),
        max_depth: mix(a.max_depth, b.max_depth),
        affected_area_km2: mix(a.affected_area_km2, b.affected_area_km2),
        affected_fraction: mix(a.affected_fraction, b.affected_fraction),
      }
    }
  }
  return timeline[timeline.length - 1]
}

export interface Peak {
  depth: number
  hour: number
  areaKm2: number
}

// Deepest modelled water over the window, and when it happens.
export function peakOf(timeline: HorizonPoint[]): Peak {
  let depth = 0
  let hour = -1
  let areaKm2 = 0
  for (const t of timeline) {
    if (t.max_depth > depth) {
      depth = t.max_depth
      hour = t.horizon_hours
    }
    if (t.affected_area_km2 > areaKm2) areaKm2 = t.affected_area_km2
  }
  return { depth, hour, areaKm2 }
}

export const sortMaps = (maps: DepthMap[]): DepthMap[] =>
  [...maps].sort((x, y) => x.horizon_hours - y.horizon_hours)

// Depth grid at a fractional horizon. The model emits snapshots at a few
// horizons; in between, the field is a per-cell linear blend of the two
// neighbouring snapshots (clamped outside the first/last one).
export function depthAt(sorted: DepthMap[], hour: number): number[][] {
  if (!sorted.length) return []
  if (hour <= sorted[0].horizon_hours) return sorted[0].depth
  const last = sorted[sorted.length - 1]
  if (hour >= last.horizon_hours) return last.depth
  let i = 1
  while (sorted[i].horizon_hours < hour) i++
  const a = sorted[i - 1]
  const b = sorted[i]
  const f = (hour - a.horizon_hours) / (b.horizon_hours - a.horizon_hours || 1)
  if (f <= 0) return a.depth
  if (f >= 1) return b.depth
  return a.depth.map((row, r) => {
    const rowB = b.depth[r] ?? []
    return row.map((v, c) => v + ((rowB[c] ?? 0) - v) * f)
  })
}

// The horizon the console opens on: when the water is deepest, or the
// short-range view when nothing is modelled to pond.
export function openingHour(a: AnalysisResult): number {
  const [lo, hi] = hourRange(a.timeline)
  const peak = peakOf(a.timeline)
  const h = peak.depth >= 0.02 ? peak.hour : 3
  return Math.min(hi, Math.max(lo, h))
}
