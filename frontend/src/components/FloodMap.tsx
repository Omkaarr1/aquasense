import { useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import type { AnalysisResult } from '../lib/types'
import { extractDangerZones, SEVERITY_STYLE, zoneTooltip, fluvialThreatZones } from '../lib/dangerZones'

// Depth color scale — matches the legend gradient (cm bands).
function depthColor(m: number): string {
  if (m < 0.02) return 'rgba(0,0,0,0)'
  if (m < 0.15) return '#bfe3ff'
  if (m < 0.3) return '#6bb8f0'
  if (m < 0.6) return '#2f7fd4'
  if (m < 1.0) return '#f59e0b'
  return '#ef4444'
}

// Renders the depth grid to a canvas dataURL (~384px square, 1 cell = n px block).
function depthToDataUrl(depth: number[][]): string {
  const n = depth.length
  const px = Math.max(2, Math.round(384 / n))
  const canvas = document.createElement('canvas')
  canvas.width = n * px
  canvas.height = n * px
  const ctx = canvas.getContext('2d')
  if (!ctx) return ''
  for (let r = 0; r < n; r++) {
    const row = depth[r] ?? []
    for (let c = 0; c < n; c++) {
      const color = depthColor(row[c] ?? 0)
      if (color === 'rgba(0,0,0,0)') continue
      ctx.fillStyle = color
      ctx.fillRect(c * px, r * px, px, px)
    }
  }
  return canvas.toDataURL()
}

function gibsDate(): string {
  const d = new Date(Date.now() - 24 * 3600 * 1000) // yesterday UTC
  return d.toISOString().slice(0, 10)
}

export default function FloodMap({ a }: { a: AnalysisResult }) {
  const elRef = useRef<HTMLDivElement | null>(null)
  const mapRef = useRef<L.Map | null>(null)
  const depthLayerRef = useRef<L.ImageOverlay | null>(null)
  const gibsLayerRef = useRef<L.TileLayer | null>(null)
  const dangerLayerRef = useRef<L.LayerGroup | null>(null)

  const maps = useMemo(
    () => [...a.depth_maps].sort((x, y) => x.horizon_hours - y.horizon_hours),
    [a.depth_maps],
  )
  const [idx, setIdx] = useState(() => {
    const i = maps.findIndex((m) => m.horizon_hours === 3)
    return i >= 0 ? i : 0
  })
  const [playing, setPlaying] = useState(false)
  const [showObserved, setShowObserved] = useState(false)

  const fluvial = useMemo(
    () => fluvialThreatZones(a.terrain.low_point, a.terrain.grid, a.river.capacity_utilization),
    [a.terrain.low_point, a.terrain.grid, a.river.capacity_utilization],
  )

  const bounds = useMemo<L.LatLngBoundsExpression>(() => {
    const g = a.terrain.grid
    return [
      [g.lat_min, g.lon_min],
      [g.lat_max, g.lon_max],
    ]
  }, [a.terrain.grid])

  // Init map once.
  useEffect(() => {
    if (!elRef.current || mapRef.current) return
    const map = L.map(elRef.current, { zoomControl: true, attributionControl: true })
    L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
      attribution: '&copy; OpenStreetMap contributors',
      maxZoom: 19,
    }).addTo(map)
    dangerLayerRef.current = L.layerGroup().addTo(map)
    L.circleMarker([a.location.lat, a.location.lon], {
      radius: 7,
      color: '#2f8fff',
      weight: 2,
      fillColor: '#fff',
      fillOpacity: 1,
    })
      .addTo(map)
      .bindTooltip(a.location.name, { permanent: true, direction: 'top', offset: [0, -8] })
    map.fitBounds(bounds, { padding: [18, 18] })
    mapRef.current = map
    return () => {
      map.remove()
      mapRef.current = null
      depthLayerRef.current = null
      gibsLayerRef.current = null
      dangerLayerRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Redraw predicted extent + danger zones when the horizon changes.
  useEffect(() => {
    const map = mapRef.current
    if (!map || !maps.length) return
    const dm = maps[Math.min(idx, maps.length - 1)]
    if (depthLayerRef.current) {
      map.removeLayer(depthLayerRef.current)
      depthLayerRef.current = null
    }
    const url = depthToDataUrl(dm.depth)
    if (url) {
      depthLayerRef.current = L.imageOverlay(url, bounds, { className: 'depth-overlay' }).addTo(map)
    }
    // Danger circles: only highly affected areas — zones whose water depth
    // reaches the flood threshold (15 cm) and that are large enough to be
    // meaningful. Sorted worst-first, capped so the map stays readable.
    const layer = dangerLayerRef.current
    if (!layer) return
    layer.clearLayers()
    const zones = extractDangerZones(dm.depth, a.terrain.grid)
      .filter((z) => z.maxDepth >= 0.15 && z.areaHa >= 0.5)
      .slice(0, 80)
    for (const z of zones) {
      const style = SEVERITY_STYLE[z.severity]
      L.circle([z.lat, z.lon], {
        radius: z.radiusM,
        color: style.color,
        weight: 2,
        opacity: 0.9,
        fillColor: style.color,
        fillOpacity: 0.2,
        className: 'danger-pulse',
      })
        .bindTooltip(zoneTooltip(z, dm.horizon_hours), {
          direction: 'top',
          offset: [0, 0],
          className: 'zone-tooltip',
        })
        .addTo(layer)
    }
    // River-driven threat (GloFAS): terrain scan marking every distinct
    // low-lying cluster exposed by the forecast surge. Dashed style.
    for (const f of fluvial) {
      L.circle([f.lat, f.lon], {
        radius: f.radiusM,
        color: '#dc2626',
        weight: 2.5,
        opacity: 0.95,
        dashArray: '7 5',
        fillColor: '#dc2626',
        fillOpacity: 0.12,
        className: 'danger-pulse',
      })
        .bindTooltip(
          `Riverine exposure · peak ${Math.round(a.river.peak_forecast_q_m3s)} m³/s · ${a.river.capacity_utilization.toFixed(1)}× bankfull ref`,
          { direction: 'top', offset: [0, 0], className: 'zone-tooltip' },
        )
        .addTo(layer)
    }
  }, [idx, maps, bounds, a.terrain.grid, fluvial, a.river])

  // Observed satellite layer toggle (NASA GIBS true color, yesterday).
  useEffect(() => {
    const map = mapRef.current
    if (!map) return
    if (showObserved && !gibsLayerRef.current) {
      gibsLayerRef.current = L.tileLayer(
        `https://gibs.earthdata.nasa.gov/wmts/epsg3857/best/MODIS_Terra_CorrectedReflectance_TrueColor/default/${gibsDate()}/GoogleMapsCompatible_Level9/{z}/{y}/{x}.jpg`,
        {
          maxNativeZoom: 9,
          maxZoom: 19,
          opacity: 0.85,
          attribution: 'NASA GIBS / MODIS',
        },
      ).addTo(map)
    } else if (!showObserved && gibsLayerRef.current) {
      map.removeLayer(gibsLayerRef.current)
      gibsLayerRef.current = null
    }
  }, [showObserved])

  // Play loop: cycle horizons.
  useEffect(() => {
    if (!playing || maps.length < 2) return
    const t = setInterval(() => setIdx((i) => (i + 1) % maps.length), 1300)
    return () => clearInterval(t)
  }, [playing, maps.length])

  const current = maps[Math.min(idx, maps.length - 1)]
  const maxDepth = current
    ? Math.max(0, ...current.depth.flat())
    : 0

  return (
    <div className="card viewport-card">
      <div className="viewport-toolbar">
        <div style={{ fontWeight: 700 }}>
          Flood map
          <span style={{ color: 'var(--text-dim)', fontWeight: 500 }}> — predicted extent + observed imagery</span>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          <button
            className={`play-btn ${showObserved ? 'playing' : ''}`}
            onClick={() => setShowObserved((v) => !v)}
            title="NASA satellite imagery of yesterday (observed surface water)"
          >
            Observed
          </button>
          <button
            className={`play-btn ${playing ? 'playing' : ''}`}
            onClick={() => setPlaying((v) => !v)}
            title="Cycle through prediction horizons"
          >
            {playing ? '⏸' : '▶'}
          </button>
        </div>
      </div>
      <div className="viewport-canvas">
        <div className="floodmap-wrap">
          <div ref={elRef} className="floodmap" />
          <div className="inspector-chip">
            <span>+{Math.round(current?.horizon_hours ?? 0)}h</span>
            <b>max depth</b>
            <span className="chip-depth">{maxDepth >= 0.02 ? `${(maxDepth * 100).toFixed(0)} cm` : '—'}</span>
          </div>
          <div className="legend">
            <div className="legend-title">Water depth</div>
            <div className="legend-gradient" />
            <div className="legend-ticks">
              <span>0</span>
              <span>15cm</span>
              <span>30cm</span>
              <span>60cm</span>
              <span>1m+</span>
            </div>
          </div>
        </div>
      </div>
      <div className="time-slider">
        <input
          type="range"
          min={0}
          max={Math.max(maps.length - 1, 0)}
          value={idx}
          onChange={(e) => setIdx(Number(e.target.value))}
        />
        <div className="slider-labels">
          {maps.map((m, i) => (
            <span key={m.horizon_hours} className={i === idx ? 'active' : ''} onClick={() => setIdx(i)}>
              +{Math.round(m.horizon_hours)}h
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}
