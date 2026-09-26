import { useEffect, useRef } from 'react'
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { buildDepthCanvas, buildHillshadeCanvas, type BBox } from '../lib/tiles'
import type { AnalysisResult } from '../lib/types'

export type BasemapKind = 'map' | 'satellite'

interface Props {
  analysis: AnalysisResult
  horizon: number
  basemap: BasemapKind
  onInspect: (info: InspectInfo | null) => void
}

export interface InspectInfo {
  cell: string
  elevM: number
  depthM: number
  lat: number
  lon: number
}

const TILES: Record<BasemapKind, { url: string; attribution: string; maxZoom: number }> = {
  map: {
    url: 'https://tile.openstreetmap.org/{z}/{x}/{y}.png',
    attribution: '© OpenStreetMap contributors',
    maxZoom: 19,
  },
  satellite: {
    url: 'https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}',
    attribution: 'Imagery © Esri, Maxar, Earthstar Geographics',
    maxZoom: 18,
  },
}

function cellLabel(r: number, c: number) {
  return `${String.fromCharCode(65 + (c % 26))}${String(r + 1).padStart(2, '0')}`
}

export default function FloodMap({ analysis, horizon, basemap, onInspect }: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const mapRef = useRef<L.Map | null>(null)
  const tileRef = useRef<L.TileLayer | null>(null)
  const depthRef = useRef<L.ImageOverlay | null>(null)
  const shadeRef = useRef<L.ImageOverlay | null>(null)
  const stateRef = useRef({ analysis, horizon })
  stateRef.current = { analysis, horizon }

  const bounds = useMemoBounds(analysis)
  const center = bounds.getCenter()

  // create the map once
  useEffect(() => {
    if (!containerRef.current || mapRef.current) return
    const m = L.map(containerRef.current, {
      zoomControl: false,
      attributionControl: true,
      scrollWheelZoom: true,
    }).fitBounds(bounds, { padding: [12, 12] })
    L.control.zoom({ position: 'bottomright' }).addTo(m)
    L.control.scale({ position: 'bottomleft', imperial: false }).addTo(m)
    m.attributionControl.setPrefix('')

    tileRef.current = L.tileLayer(TILES.map.url, {
      attribution: TILES.map.attribution,
      maxZoom: TILES.map.maxZoom,
    }).addTo(m)

    // hillshade relief overlay (static per analysis)
    const g = stateRef.current.analysis.terrain.grid
    try {
      const hs = buildHillshadeCanvas(g.heights)
      shadeRef.current = L.imageOverlay(hs.toDataURL(), bounds, { opacity: 0.22, interactive: false, className: 'shade-overlay' }).addTo(m)
    } catch { /* tainted canvas — skip relief */ }

    // smooth crossfade for overlay swaps
    const style = document.createElement('style')
    style.textContent = '.leaflet-overlay-pane img.overlay-crossfade { transition: opacity .55s ease; }'
    document.head.appendChild(style)

    m.on('click', (e: L.LeafletMouseEvent) => {
      const { analysis: a } = stateRef.current
      const g2 = a.terrain.grid
      const fx = (e.latlng.lng - g2.lon_min) / (g2.lon_max - g2.lon_min)
      const fy = (g2.lat_max - e.latlng.lat) / (g2.lat_max - g2.lat_min)
      const n = g2.size
      const c = Math.round(fx * (n - 1))
      const r = Math.round(fy * (n - 1))
      if (r < 0 || r >= n || c < 0 || c >= n) {
        onInspect(null)
        return
      }
      const cur = stateRef.current.horizon
      const dm = a.depth_maps.find((d) => d.horizon_hours === cur)
      onInspect({
        cell: cellLabel(r, c),
        elevM: Math.round(g2.heights[r][c]),
        depthM: dm ? dm.depth[r][c] : 0,
        lat: e.latlng.lat,
        lon: e.latlng.lng,
      })
    })

    mapRef.current = m
    return () => {
      m.remove()
      mapRef.current = null
      style.remove()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // swap basemap when toggled
  useEffect(() => {
    const m = mapRef.current
    if (!m || !tileRef.current) return
    m.removeLayer(tileRef.current)
    const t = TILES[basemap]
    tileRef.current = L.tileLayer(t.url, { attribution: t.attribution, maxZoom: t.maxZoom })
    tileRef.current.addTo(m)
    tileRef.current.bringToBack()
  }, [basemap])

  // update the depth field overlay when horizon changes
  useEffect(() => {
    const m = mapRef.current
    if (!m) return
    const g = analysis.terrain.grid
    const dm = analysis.depth_maps.find((d) => d.horizon_hours === horizon)
    try {
      const canvas = buildDepthCanvas(dm ? dm.depth : g.heights.map((row) => row.map(() => 0)))
      const url = canvas.toDataURL()
      if (!depthRef.current) {
        depthRef.current = L.imageOverlay(url, bounds, {
          opacity: 0.85, interactive: false, className: 'overlay-crossfade depth-overlay',
        }).addTo(m)
      } else {
        depthRef.current.setUrl(url)
        depthRef.current.setOpacity(0.85)
      }
    } catch { /* tainted canvas — no overlay */ }
  }, [analysis, horizon, bounds])

  // refit when the location changes
  useEffect(() => {
    mapRef.current?.fitBounds(bounds, { padding: [12, 12] })
  }, [bounds])

  return (
    <div className="floodmap-wrap">
      <div ref={containerRef} className="floodmap" />
      <div className="map-center-dot" title={`${analysis.location.name} · ${center.lat.toFixed(3)}, ${center.lng.toFixed(3)}`} />
    </div>
  )
}

function useMemoBounds(analysis: AnalysisResult): L.LatLngBounds {
  // recompute only when the analyzed location changes
  const ref = useRef<L.LatLngBounds | null>(null)
  const g = analysis.terrain.grid
  const key = `${g.lat_min},${g.lon_min}`
  const keyRef = useRef('')
  if (ref.current === null || keyRef.current !== key) {
    const bbox: BBox = { latMin: g.lat_min, latMax: g.lat_max, lonMin: g.lon_min, lonMax: g.lon_max }
    ref.current = L.latLngBounds([bbox.latMin, bbox.lonMin], [bbox.latMax, bbox.lonMax])
    keyRef.current = key
  }
  return ref.current
}
