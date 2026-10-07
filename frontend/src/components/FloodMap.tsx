import { useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import type { AnalysisResult } from '../lib/types'
import { extractDangerZones, SEVERITY_STYLE, zoneTooltip, fluvialThreatZones } from '../lib/dangerZones'
import { renderDepthField, renderHillshade, renderFluvialWash } from '../lib/mapRender'

function gibsDate(): string {
  const d = new Date(Date.now() - 24 * 3600 * 1000) // yesterday UTC
  return d.toISOString().slice(0, 10)
}

export default function FloodMap({ a }: { a: AnalysisResult }) {
  const elRef = useRef<HTMLDivElement | null>(null)
  const mapRef = useRef<L.Map | null>(null)
  const depthLayerRef = useRef<L.ImageOverlay | null>(null)
  const hillLayerRef = useRef<L.ImageOverlay | null>(null)
  const fluvialLayerRef = useRef<L.ImageOverlay | null>(null)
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

  // Static per-analysis underlays: terrain relief + river exposure wash.
  const hillshadeUrl = useMemo(
    () => renderHillshade(a.terrain.grid.heights, a.terrain.grid.cell_meters),
    [a.terrain.grid.heights, a.terrain.grid.cell_meters],
  )
  const fluvialWashUrl = useMemo(
    () => renderFluvialWash(a.terrain.low_point, a.river.capacity_utilization),
    [a.terrain.low_point, a.river.capacity_utilization],
  )

  // Init map once.
  useEffect(() => {
    if (!elRef.current || mapRef.current) return
    const map = L.map(elRef.current, { zoomControl: true, attributionControl: true })
    L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
      attribution: '&copy; OpenStreetMap contributors',
      maxZoom: 19,
    }).addTo(map)
    if (hillshadeUrl) {
      hillLayerRef.current = L.imageOverlay(hillshadeUrl, bounds, { className: 'terrain-hillshade', interactive: false }).addTo(map)
    }
    if (fluvialWashUrl) {
      fluvialLayerRef.current = L.imageOverlay(fluvialWashUrl, bounds, { className: 'fluvial-wash', interactive: false }).addTo(map)
    }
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
      hillLayerRef.current = null
      fluvialLayerRef.current = null
      gibsLayerRef.current = null
      dangerLayerRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Redraw predicted extent + impact zones when the horizon changes.
  useEffect(() => {
    const map = mapRef.current
    if (!map || !maps.length) return
    const dm = maps[Math.min(idx, maps.length - 1)]
    if (depthLayerRef.current) {
      map.removeLayer(depthLayerRef.current)
      depthLayerRef.current = null
    }
    const url = renderDepthField(dm.depth)
    if (url) {
      depthLayerRef.current = L.imageOverlay(url, bounds, { className: 'depth-overlay', interactive: false }).addTo(map)
    }
    // Impact zones: connected clusters of standing water, worst-first.
    // Compact markers anchor tooltips; the smoothed field + contours show
    // the true extent. Only zones at/above the 15 cm flood threshold and
    // large enough to be meaningful.
    const layer = dangerLayerRef.current
    if (!layer) return
    layer.clearLayers()
    const zones = extractDangerZones(dm.depth, a.terrain.grid)
      .filter((z) => z.maxDepth >= 0.15 && z.areaHa >= 0.5)
      .slice(0, 12)
    for (const z of zones) {
      const style = SEVERITY_STYLE[z.severity]
      L.circle([z.lat, z.lon], {
        radius: Math.min(Math.max(z.radiusM, 40), 200),
        color: style.color,
        weight: 2,
        opacity: 0.9,
        fillColor: style.color,
        fillOpacity: 0.12,
        className: 'danger-pulse',
      })
        .bindTooltip(zoneTooltip(z, dm.horizon_hours), {
          direction: 'top',
          offset: [0, 0],
          className: 'zone-tooltip',
        })
        .addTo(layer)
    }
    // River-driven exposure anchors (the red wash shows the extent).
    for (const f of fluvial) {
      L.circleMarker([f.lat, f.lon], {
        radius: 9,
        color: '#dc2626',
        weight: 2,
        opacity: 0.95,
        fillColor: '#dc2626',
        fillOpacity: 0.18,
        className: 'danger-pulse',
      })
        .bindTooltip(
          `Riverine exposure · peak ${Math.round(a.river.peak_forecast_q_m3s)} m³/s · ${a.river.capacity_utilization.toFixed(1)}× bankfull ref`,
          { direction: 'top', offset: [0, 0], className: 'zone-tooltip' },
        )
        .addTo(layer)
    }
    // Keep the vector layer above the freshly re-added depth image.
    map.removeLayer(layer)
    map.addLayer(layer)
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
    <div className="panel viewport-panel">
      <div className="viewport-toolbar">
        <div className="vt-title">
          <b>02 · Flood map</b>
          <span>predicted extent · depth contours · terrain relief</span>
        </div>
        <div className="vt-actions">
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
            <div className="legend-title">Predicted water depth</div>
            <div className="legend-gradient" />
            <div className="legend-ticks">
              <span>0</span>
              <span>15cm</span>
              <span>30cm</span>
              <span>60cm</span>
              <span>1m+</span>
            </div>
            <div className="legend-extra">
              <span><i className="lg lg-c15" />15 cm contour</span>
              <span><i className="lg lg-c30" />30 cm contour</span>
              <span><i className="lg lg-c60" />60 cm contour</span>
              <span><i className="lg lg-wash" />river exposure</span>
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
