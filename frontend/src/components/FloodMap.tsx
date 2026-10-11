import { useEffect, useMemo, useRef, useState } from 'react'
import { Map as MlMap, Marker, NavigationControl, setWorkerUrl } from 'maplibre-gl'
import type { CanvasSource, LngLatBoundsLike } from 'maplibre-gl'
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url'
import 'maplibre-gl/dist/maplibre-gl.css'
import type { AnalysisResult } from '../lib/types'
import { extractDangerZones, FLOOD_DEPTH_M, fluvialThreatZones, SEVERITY_STYLE, zoneTooltip } from '../lib/dangerZones'
import { depthLegendCss, paintDepth, paintExposure } from '../lib/mapRender'
import { buildFlowField, FLOW_COLOR, FlowParticles } from '../lib/flowField'
import { applyPalette, buildings3d, BUILDINGS_3D_ID, buildStyle, domainPaint, LABEL_ANCHOR } from '../lib/mapStyle'
import { useTheme } from '../lib/theme'
import { depthAt, fmtDepth, fmtFlow, fmtHour, sortMaps } from '../lib/risk'

setWorkerUrl(workerUrl)

// Overlay canvases are painted at 8 px per grid cell.
const CANVAS_PX = 768
const PITCH_3D = 54
const BEARING_3D = -20

type LayerKey = 'depth' | 'flow' | 'exposure' | 'buildings'

const LAYER_LABELS: Record<LayerKey, string> = {
  depth: 'Water depth',
  flow: 'Runoff paths',
  exposure: 'River exposure',
  buildings: 'Buildings',
}

// Map layer id behind each toggle.
const LAYER_IDS: Record<LayerKey, string> = {
  depth: 'depth',
  flow: 'flow',
  exposure: 'exposure',
  buildings: BUILDINGS_3D_ID,
}

interface Probe {
  r: number
  c: number
  lat: number
  lon: number
}

function makeCanvas(): HTMLCanvasElement {
  const c = document.createElement('canvas')
  c.width = CANVAS_PX
  c.height = CANVAS_PX
  return c
}

// A paused canvas source only re-uploads its texture while "playing": flip it
// on for exactly one rendered frame.
function refreshCanvas(map: MlMap, id: string) {
  const src = map.getSource(id) as CanvasSource | undefined
  if (!src?.play) return
  src.play()
  map.once('render', () => src.pause())
}

function markerEl(className: string, label: string, tip: string, color?: string): HTMLDivElement {
  const el = document.createElement('div')
  el.className = className
  if (color) el.style.setProperty('--c', color)
  el.dataset.tip = tip
  const ring = document.createElement('span')
  ring.className = 'mk-ring'
  const text = document.createElement('span')
  text.className = 'mk-label'
  text.textContent = label
  el.append(ring, text)
  return el
}

export default function FloodMap({ a, hour }: { a: AnalysisResult; hour: number }) {
  const elRef = useRef<HTMLDivElement | null>(null)
  const mapRef = useRef<MlMap | null>(null)
  const depthCanvasRef = useRef<HTMLCanvasElement | null>(null)
  const exposureCanvasRef = useRef<HTMLCanvasElement | null>(null)
  const particlesRef = useRef<FlowParticles | null>(null)
  const zoneMarkersRef = useRef<Marker[]>([])
  const riverMarkersRef = useRef<Marker[]>([])

  const theme = useTheme()
  const grid = a.terrain.grid
  const maps = useMemo(() => sortMaps(a.depth_maps), [a.depth_maps])
  const riverThreat = a.river.available && a.river.capacity_utilization >= 0.8
  const reducedMotion = useMemo(() => window.matchMedia('(prefers-reduced-motion: reduce)').matches, [])

  const [ready, setReady] = useState(false)
  const [failed, setFailed] = useState('')
  const [view3d, setView3d] = useState(true)
  const [satellite, setSatellite] = useState(false)
  const [layers, setLayers] = useState<Record<LayerKey, boolean>>({
    depth: true,
    flow: !reducedMotion,
    exposure: true,
    buildings: true,
  })
  const [hover, setHover] = useState<Probe | null>(null)
  const [pinned, setPinned] = useState<Probe | null>(null)
  const [wet, setWet] = useState(true)

  const bounds = useMemo<LngLatBoundsLike>(
    () => [[grid.lon_min, grid.lat_min], [grid.lon_max, grid.lat_max]],
    [grid],
  )
  // Flat cities need help for relief to read at all; real hills do not.
  const exaggeration = useMemo(() => {
    const relief = Math.max(1, a.terrain.max_elev - a.terrain.min_elev)
    return Math.min(2.2, Math.max(1, 150 / relief))
  }, [a.terrain.max_elev, a.terrain.min_elev])

  const depth = useMemo(() => depthAt(maps, hour), [maps, hour])

  // Build the map once per analysis.
  useEffect(() => {
    const el = elRef.current
    if (!el) return
    let map: MlMap
    try {
      map = new MlMap({
        container: el,
        style: buildStyle(theme),
        center: [a.location.lon, a.location.lat],
        zoom: 11,
        maxPitch: 72,
        attributionControl: { compact: true },
        // On touch screens a one-finger drag scrolls the page, two fingers move the map.
        cooperativeGestures: window.matchMedia('(pointer: coarse)').matches,
      })
    } catch (e) {
      setFailed(e instanceof Error ? e.message : String(e))
      return
    }
    mapRef.current = map
    map.on('error', (e) => console.warn('map:', e.error?.message ?? e))
    map.addControl(new NavigationControl({ visualizePitch: true }), 'bottom-right')

    const depthCanvas = makeCanvas()
    const flowCanvas = makeCanvas()
    const exposureCanvas = makeCanvas()
    depthCanvasRef.current = depthCanvas
    exposureCanvasRef.current = exposureCanvas
    particlesRef.current = new FlowParticles(flowCanvas, buildFlowField(grid.heights, grid.cell_meters))

    // Set up on `style.load`, not `load`: overlays and the camera should not
    // wait for every basemap and terrain tile to arrive.
    map.once('style.load', () => {
      const corners: [[number, number], [number, number], [number, number], [number, number]] = [
        [grid.lon_min, grid.lat_max],
        [grid.lon_max, grid.lat_max],
        [grid.lon_max, grid.lat_min],
        [grid.lon_min, grid.lat_min],
      ]
      const overlays: [string, HTMLCanvasElement, number][] = [
        ['exposure', exposureCanvas, 0.9],
        ['depth', depthCanvas, 0.95],
        ['flow', flowCanvas, 0.85],
      ]
      for (const [id, canvas, opacity] of overlays) {
        map.addSource(id, { type: 'canvas', canvas, coordinates: corners, animate: false })
        map.addLayer(
          { id, type: 'raster', source: id, paint: { 'raster-opacity': opacity, 'raster-fade-duration': 0 } },
          LABEL_ANCHOR,
        )
      }
      map.addLayer(buildings3d(theme), LABEL_ANCHOR)

      // Spotlight the model domain: everything outside the analysed square
      // is dimmed, and the square itself gets a hairline frame.
      const ring = [...corners, corners[0]]
      map.addSource('domain', {
        type: 'geojson',
        data: {
          type: 'FeatureCollection',
          features: [
            {
              type: 'Feature',
              properties: { kind: 'mask' },
              geometry: {
                type: 'Polygon',
                coordinates: [[[-180, -85], [180, -85], [180, 85], [-180, 85], [-180, -85]], ring],
              },
            },
            { type: 'Feature', properties: { kind: 'frame' }, geometry: { type: 'LineString', coordinates: ring } },
          ],
        },
      })
      map.addLayer(
        {
          id: 'domain-mask',
          type: 'fill',
          source: 'domain',
          filter: ['==', ['get', 'kind'], 'mask'],
          paint: { 'fill-color': domainPaint(theme).mask, 'fill-opacity': domainPaint(theme).maskOpacity },
        },
        LABEL_ANCHOR,
      )
      map.addLayer(
        {
          id: 'domain-frame',
          type: 'line',
          source: 'domain',
          filter: ['==', ['get', 'kind'], 'frame'],
          paint: { 'line-color': domainPaint(theme).frame, 'line-opacity': 0.55, 'line-width': 1, 'line-dasharray': [3, 3] },
        },
        LABEL_ANCHOR,
      )

      new Marker({ element: markerEl('mk mk-loc', a.location.name, ''), anchor: 'center' })
        .setLngLat([a.location.lon, a.location.lat])
        .addTo(map)

      // Drop in from above the region onto the model domain.
      const cam = map.cameraForBounds(bounds, { padding: 56 })
      if (cam?.center !== undefined && cam.zoom !== undefined) {
        const end = { center: cam.center, zoom: cam.zoom + 0.3, pitch: PITCH_3D, bearing: BEARING_3D }
        if (reducedMotion) {
          map.jumpTo(end)
        } else {
          map.jumpTo({ center: cam.center, zoom: cam.zoom - 2.2 })
          map.flyTo({ ...end, duration: 2800, essential: true })
        }
      }
      setReady(true)
    })

    const cellAt = (lng: number, lat: number): Probe | null => {
      const n = grid.size || grid.heights.length
      const c = Math.floor(((lng - grid.lon_min) / (grid.lon_max - grid.lon_min)) * n)
      const r = Math.floor(((grid.lat_max - lat) / (grid.lat_max - grid.lat_min)) * n)
      if (r < 0 || c < 0 || r >= n || c >= n) return null
      return { r, c, lat, lon: lng }
    }
    map.on('mousemove', (e) => {
      const p = cellAt(e.lngLat.lng, e.lngLat.lat)
      setHover((cur) => (cur && p && cur.r === p.r && cur.c === p.c ? cur : p))
    })
    map.on('mouseout', () => setHover(null))
    map.on('click', (e) => {
      const p = cellAt(e.lngLat.lng, e.lngLat.lat)
      setPinned((cur) => (p && !(cur && cur.r === p.r && cur.c === p.c) ? p : null))
    })

    const ro = new ResizeObserver(() => map.resize())
    ro.observe(el)

    return () => {
      ro.disconnect()
      map.remove()
      mapRef.current = null
      particlesRef.current = null
      zoneMarkersRef.current = []
      riverMarkersRef.current = []
    }
    // The component is keyed by analysis id, so `a` is stable for its lifetime.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Repaint the water field as the time cursor moves.
  useEffect(() => {
    const map = mapRef.current
    const canvas = depthCanvasRef.current
    if (!ready || !map || !canvas) return
    setWet(paintDepth(canvas, depth, theme))
    refreshCanvas(map, 'depth')

    // Impact zones: connected pools of standing water, worst first.
    for (const m of zoneMarkersRef.current) m.remove()
    zoneMarkersRef.current = []
    if (!layers.depth) return
    const zones = extractDangerZones(depth, grid)
      .filter((z) => (z.maxDepth >= FLOOD_DEPTH_M && z.areaHa >= 0.5) || z.areaHa >= 1.5)
      .slice(0, 6)
    zoneMarkersRef.current = zones.map((z) =>
      new Marker({
        element: markerEl('mk mk-zone', fmtDepth(z.maxDepth), zoneTooltip(z, hour), SEVERITY_STYLE[z.severity].color),
        anchor: 'center',
      })
        .setLngLat([z.lon, z.lat])
        .addTo(map),
    )
  }, [ready, depth, hour, grid, layers.depth, theme])

  // Theme: re-skin the basemap in place and repaint the theme-dependent
  // overlays (the depth field repaints through its own effect).
  useEffect(() => {
    const map = mapRef.current
    const particles = particlesRef.current
    if (!ready || !map) return
    applyPalette(map, theme)
    if (exposureCanvasRef.current) {
      paintExposure(exposureCanvasRef.current, a.terrain.low_point, a.river.available ? a.river.capacity_utilization : 0, theme)
      refreshCanvas(map, 'exposure')
    }
    if (particles) {
      particles.color = FLOW_COLOR[theme]
      particles.clear()
      refreshCanvas(map, 'flow')
    }
  }, [ready, theme, a.terrain.low_point, a.river])

  // Runoff particles: animate only while the layer is on and the tab is visible.
  useEffect(() => {
    const map = mapRef.current
    const particles = particlesRef.current
    if (!ready || !map || !particles || !layers.flow) return
    const src = map.getSource('flow') as CanvasSource | undefined
    src?.play()
    let raf = 0
    let last = 0
    const tick = (t: number) => {
      raf = requestAnimationFrame(tick)
      if (document.hidden || t - last < 30) return
      last = t
      particles.step()
    }
    raf = requestAnimationFrame(tick)
    return () => {
      cancelAnimationFrame(raf)
      src?.pause()
    }
  }, [ready, layers.flow])

  // Layer visibility + river-exposure anchors.
  useEffect(() => {
    const map = mapRef.current
    if (!ready || !map) return
    for (const key of Object.keys(LAYER_IDS) as LayerKey[]) {
      map.setLayoutProperty(LAYER_IDS[key], 'visibility', layers[key] ? 'visible' : 'none')
    }
    map.setLayoutProperty('satellite', 'visibility', satellite ? 'visible' : 'none')
    map.setPaintProperty('domain-mask', 'fill-opacity', satellite ? 0.62 : domainPaint(theme).maskOpacity)

    for (const m of riverMarkersRef.current) m.remove()
    riverMarkersRef.current = []
    if (!layers.exposure || !riverThreat) return
    const tip = `Riverine exposure · peak ${fmtFlow(a.river.peak_forecast_q_m3s)} m³/s · ${a.river.capacity_utilization.toFixed(2)}× bankfull reference`
    riverMarkersRef.current = fluvialThreatZones(a.terrain.low_point, grid, a.river.capacity_utilization, 3).map((f) =>
      new Marker({ element: markerEl('mk mk-river', '', tip), anchor: 'center' }).setLngLat([f.lon, f.lat]).addTo(map),
    )
  }, [ready, layers, satellite, riverThreat, a.river, a.terrain.low_point, grid, theme])

  // 2D / 3D camera + terrain mesh.
  useEffect(() => {
    const map = mapRef.current
    if (!ready || !map) return
    map.setTerrain(view3d ? { source: 'dem-terrain', exaggeration } : null)
    // The opening fly-in already lands on the 3D camera.
    if (view3d && map.isMoving()) return
    map.easeTo({
      pitch: view3d ? PITCH_3D : 0,
      bearing: view3d ? BEARING_3D : 0,
      duration: reducedMotion ? 0 : 900,
    })
  }, [ready, view3d, exaggeration, reducedMotion])

  const probe = pinned ?? hover
  const toggle = (key: LayerKey) => setLayers((l) => ({ ...l, [key]: !l[key] }))
  const spanKm = ((grid.cell_meters * (grid.size || grid.heights.length)) / 1000).toFixed(1)

  return (
    <div className="map-stage">
      <div ref={elRef} className="map-canvas" />

      {failed && (
        <div className="map-fallback">
          <b>The map could not start.</b>
          <span>This browser did not provide WebGL ({failed}). The rest of the analysis is unaffected.</span>
        </div>
      )}
      {!ready && !failed && <div className="map-fallback map-fallback-quiet">Loading map…</div>}

      <div className="map-ui map-ui-tl">
        <div className="seg" role="group" aria-label="Map view">
          <button className={view3d ? 'on' : ''} aria-pressed={view3d} onClick={() => setView3d(true)}>3D</button>
          <button className={!view3d ? 'on' : ''} aria-pressed={!view3d} onClick={() => setView3d(false)}>2D</button>
        </div>
        <div className="seg" role="group" aria-label="Basemap">
          <button className={!satellite ? 'on' : ''} aria-pressed={!satellite} onClick={() => setSatellite(false)}>Map</button>
          <button className={satellite ? 'on' : ''} aria-pressed={satellite} onClick={() => setSatellite(true)}>Satellite</button>
        </div>
        <div className="layer-list">
          {(Object.keys(LAYER_LABELS) as LayerKey[])
            .filter((k) => k !== 'exposure' || riverThreat)
            .map((k) => (
              <button key={k} className={`layer-chip${layers[k] ? ' on' : ''}`} aria-pressed={layers[k]} onClick={() => toggle(k)}>
                <i className={`swatch swatch-${k}`} />
                {LAYER_LABELS[k]}
              </button>
            ))}
        </div>
      </div>

      <ProbeCard a={a} probe={probe} pinned={pinned !== null} depth={depth} hour={hour} />

      {ready && layers.depth && !wet && (
        <div className="map-note">No standing water modelled at {fmtHour(hour)}</div>
      )}

      <div className="map-ui map-ui-bl legend">
        <div className="legend-title">Predicted water depth</div>
        <div className="legend-gradient" style={{ background: depthLegendCss(theme) }} />
        <div className="legend-ticks">
          <span style={{ left: '0%' }}>0</span>
          <span style={{ left: '15%' }}>15</span>
          <span style={{ left: '30%' }}>30</span>
          <span style={{ left: '60%' }}>60</span>
          <span style={{ left: '100%' }}>100+ cm</span>
        </div>
        <div className="legend-keys">
          <span><i className="key key-contour" />15 · 30 · 60 cm contours</span>
          <span><i className="key key-flow" />downhill runoff paths</span>
          {riverThreat && <span><i className="key key-river" />river surge exposure</span>}
        </div>
        <div className="legend-foot">model domain {spanKm} × {spanKm} km · {Math.round(grid.cell_meters)} m cells</div>
      </div>
    </div>
  )
}

function ProbeCard({
  a, probe, pinned, depth, hour,
}: {
  a: AnalysisResult
  probe: Probe | null
  pinned: boolean
  depth: number[][]
  hour: number
}) {
  const maps = useMemo(() => sortMaps(a.depth_maps), [a.depth_maps])
  if (!probe) {
    return (
      <div className="map-ui map-ui-tr probe probe-idle">
        <span className="probe-title">Probe</span>
        Hover the map to read any cell · click to pin
      </div>
    )
  }
  const { r, c } = probe
  const elev = a.terrain.grid.heights[r]?.[c] ?? 0
  const d = depth[r]?.[c] ?? 0
  const low = a.terrain.low_point[r]?.[c] ?? 0
  const rel = elev - a.terrain.center_elev
  const ground = low >= 0.6 ? 'Deep depression' : low >= 0.3 ? 'Local depression' : low > 0.05 ? 'Slight hollow' : 'Free-draining'
  const series = maps.map((m) => ({ h: m.horizon_hours, d: m.depth[r]?.[c] ?? 0 }))
  const top = Math.max(0.15, ...series.map((s) => s.d))

  return (
    <div className={`map-ui map-ui-tr probe${pinned ? ' probe-pinned' : ''}`}>
      <div className="probe-head">
        <span className="probe-title">{pinned ? 'Pinned cell' : 'Probe'}</span>
        <span>{Math.abs(probe.lat).toFixed(4)}°{probe.lat >= 0 ? 'N' : 'S'} {Math.abs(probe.lon).toFixed(4)}°{probe.lon >= 0 ? 'E' : 'W'}</span>
      </div>
      <div className="probe-grid">
        <div>
          <span>Water · {fmtHour(hour)}</span>
          <b className={d >= 0.02 ? 'wet' : ''}>{d >= 0.02 ? fmtDepth(d) : 'dry'}</b>
        </div>
        <div>
          <span>Elevation</span>
          <b>{elev.toFixed(0)} m <small>{rel >= 0 ? '+' : '−'}{Math.abs(rel).toFixed(0)}</small></b>
        </div>
        <div className="probe-wide">
          <span>Ground</span>
          <b>{ground}</b>
        </div>
      </div>
      <div className="probe-spark" aria-label="Water depth at this cell for each model snapshot">
        {series.map((s) => (
          <div key={s.h} className="probe-bar">
            <i style={{ height: `${Math.max(3, (s.d / top) * 100)}%`, opacity: s.d >= 0.02 ? 1 : 0.28 }} />
            <span>{fmtHour(s.h)}</span>
          </div>
        ))}
      </div>
    </div>
  )
}
