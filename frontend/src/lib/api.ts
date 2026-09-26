import type { AnalysisResult, GeocodeResult } from './types'

// Default to same-origin: the Go server embeds and serves this frontend.
const BASE = import.meta.env.VITE_API_URL ?? ''

export async function geocode(q: string, signal?: AbortSignal): Promise<GeocodeResult[]> {
  const res = await fetch(`${BASE}/api/geocode?q=${encodeURIComponent(q)}`, { signal })
  if (!res.ok) throw new Error(`geocode failed: ${res.status}`)
  const data = await res.json()
  return data.results ?? []
}

export async function analyze(loc: {
  lat: number
  lon: number
  name?: string
  country?: string
  admin1?: string
  population?: number
}): Promise<AnalysisResult> {
  const p = new URLSearchParams({
    lat: String(loc.lat),
    lon: String(loc.lon),
    name: loc.name ?? '',
    country: loc.country ?? '',
    admin1: loc.admin1 ?? '',
    population: String(loc.population ?? 0),
  })
  const res = await fetch(`${BASE}/api/analyze?${p.toString()}`)
  if (!res.ok) {
    const body = await res.json().catch(() => ({}))
    throw new Error(body.error ?? `analyze failed: ${res.status}`)
  }
  return res.json()
}
