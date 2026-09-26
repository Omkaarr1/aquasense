// Basemap tile stitching: drapes real map cartography over the terrain mesh.
// CARTO Voyager (light cartography) and Esri World Imagery (satellite), both
// free with attribution and CORS-enabled for browser use.

export interface BBox {
  latMin: number
  latMax: number
  lonMin: number
  lonMax: number
}

interface TileURL {
  url: (z: number, x: number, y: number) => string
  attribution: string
}

export const BASEMAPS: Record<'map' | 'satellite', TileURL> = {
  map: {
    url: (z, x, y) => `https://basemaps.cartocdn.com/rastertiles/voyager/${z}/${x}/${y}.png`,
    attribution: '© OpenStreetMap contributors © CARTO',
  },
  satellite: {
    url: (z, x, y) =>
      `https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/${z}/${y}/${x}`,
    attribution: 'Imagery © Esri, Maxar, Earthstar Geographics',
  },
}

function lonToWorldPx(lon: number, z: number) {
  return ((lon + 180) / 360) * Math.pow(2, z) * 256
}

function latToWorldPx(lat: number, z: number) {
  const s = Math.sin((lat * Math.PI) / 180)
  return ((0.5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI)) * Math.pow(2, z) * 256)
}

function loadImage(url: string): Promise<HTMLImageElement | null> {
  return new Promise((resolve) => {
    const img = new Image()
    img.crossOrigin = 'anonymous'
    img.onload = () => resolve(img)
    img.onerror = () => resolve(null)
    img.src = url
  })
}

/**
 * Builds a north-up canvas texture covering the bbox at a zoom chosen so the
 * canvas stays within ~1400px. Returns null if no tiles could be fetched.
 */
export async function buildBasemapCanvas(
  bbox: BBox,
  kind: 'map' | 'satellite',
  heights: number[][],
): Promise<{ canvas: HTMLCanvasElement; attribution: string } | null> {
  const spanLon = Math.max(bbox.lonMax - bbox.lonMin, 1e-5)

  // pick zoom: largest z where the lon span fits in ~1200px
  let z = 15
  for (let cand = 17; cand >= 10; cand--) {
    const px = (spanLon / 360) * Math.pow(2, cand) * 256
    if (px <= 1200) {
      z = cand
      break
    }
  }

  const x0 = lonToWorldPx(bbox.lonMin, z)
  const x1 = lonToWorldPx(bbox.lonMax, z)
  const y0 = latToWorldPx(bbox.latMax, z) // north → smaller y
  const y1 = latToWorldPx(bbox.latMin, z)
  const w = Math.round(x1 - x0)
  const h = Math.round(y1 - y0)
  if (w < 8 || h < 8 || w > 2400 || h > 2400) return null

  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.fillStyle = '#e8eef5'
  ctx.fillRect(0, 0, w, h)

  const basemap = BASEMAPS[kind]
  const tx0 = Math.floor(x0 / 256)
  const tx1 = Math.floor(x1 / 256)
  const ty0 = Math.floor(y0 / 256)
  const ty1 = Math.floor(y1 / 256)

  const jobs: Promise<void>[] = []
  for (let tx = tx0; tx <= tx1; tx++) {
    for (let ty = ty0; ty <= ty1; ty++) {
      jobs.push(
        loadImage(basemap.url(z, tx, ty)).then((img) => {
          if (!img) return
          const px = tx * 256 - x0
          const py = ty * 256 - y0
          ctx.drawImage(img, px, py)
        }),
      )
    }
  }
  await Promise.all(jobs)

  // Bake hillshade from the elevation grid so relief is readable under the map.
  if (heights && heights.length > 1) {
    const n = heights.length
    const shade = document.createElement('canvas')
    shade.width = n
    shade.height = n
    const sctx = shade.getContext('2d')
    if (sctx) {
      const img = sctx.createImageData(n, n)
      for (let r = 0; r < n; r++) {
        for (let c = 0; c < n; c++) {
          const hr = Math.max(0, r - 1)
          const hc = Math.min(n - 1, c + 1)
          const dz = heights[hr][c] - heights[r][hc]
          // NW light: brighter when terrain rises toward SE, darker toward NW
          const b = Math.max(0.55, Math.min(1.25, 0.88 + dz * 0.012))
          const i = (r * n + c) * 4
          img.data[i] = 255 * b
          img.data[i + 1] = 255 * b
          img.data[i + 2] = 255 * b
          img.data[i + 3] = 255
        }
      }
      sctx.putImageData(img, 0, 0)
      ctx.globalCompositeOperation = 'multiply'
      ctx.imageSmoothingEnabled = true
      ctx.globalAlpha = 0.55
      ctx.drawImage(shade, 0, 0, w, h)
      ctx.globalCompositeOperation = 'source-over'
      ctx.globalAlpha = 1
    }
  }

  return { canvas, attribution: basemap.attribution }
}

// Depth color ramp: transparent when dry, cyan → blue → red as depth grows.
const DEPTH_STOPS: [number, [number, number, number, number]][] = [
  [0.0, [120, 200, 255, 0]],
  [0.03, [130, 205, 255, 90]],
  [0.10, [60, 160, 255, 140]],
  [0.25, [30, 110, 245, 180]],
  [0.50, [255, 170, 60, 200]],
  [0.80, [235, 60, 60, 215]],
]

function depthColor(d: number): [number, number, number, number] {
  if (d <= DEPTH_STOPS[0][0]) return DEPTH_STOPS[0][1]
  for (let i = 1; i < DEPTH_STOPS.length; i++) {
    if (d <= DEPTH_STOPS[i][0]) {
      const [d0, c0] = DEPTH_STOPS[i - 1]
      const [d1, c1] = DEPTH_STOPS[i]
      const t = (d - d0) / (d1 - d0)
      return [
        Math.round(c0[0] + (c1[0] - c0[0]) * t),
        Math.round(c0[1] + (c1[1] - c0[1]) * t),
        Math.round(c0[2] + (c1[2] - c0[2]) * t),
        Math.round(c0[3] + (c1[3] - c0[3]) * t),
      ]
    }
  }
  return DEPTH_STOPS[DEPTH_STOPS.length - 1][1]
}

/**
 * Smooth water-depth field: a small n×n canvas upscaled with bilinear
 * filtering gives silky gradients instead of blocky cells.
 */
export function buildDepthCanvas(depth: number[][]): HTMLCanvasElement {
  const n = depth.length
  const small = document.createElement('canvas')
  small.width = n
  small.height = n
  const sctx = small.getContext('2d')!
  const img = sctx.createImageData(n, n)
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      const [rr, gg, bb, aa] = depthColor(depth[r][c])
      const i = (r * n + c) * 4
      img.data[i] = rr
      img.data[i + 1] = gg
      img.data[i + 2] = bb
      img.data[i + 3] = aa
    }
  }
  sctx.putImageData(img, 0, 0)

  const out = document.createElement('canvas')
  out.width = 512
  out.height = 512
  const octx = out.getContext('2d')!
  octx.imageSmoothingEnabled = true
  octx.imageSmoothingQuality = 'high'
  octx.drawImage(small, 0, 0, 512, 512)
  return out
}

/**
 * Grayscale hillshade relief from the elevation grid (static overlay).
 */
export function buildHillshadeCanvas(heights: number[][]): HTMLCanvasElement {
  const n = heights.length
  const canvas = document.createElement('canvas')
  canvas.width = n
  canvas.height = n
  const ctx = canvas.getContext('2d')!
  const img = ctx.createImageData(n, n)
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      const hr = Math.max(0, r - 1)
      const hc = Math.min(n - 1, c + 1)
      const dz = heights[hr][c] - heights[r][hc]
      // NW light: brighter slopes facing the light, darker away
      const b = Math.max(0.55, Math.min(1.25, 0.88 + dz * 0.012))
      const i = (r * n + c) * 4
      img.data[i] = 255 * b
      img.data[i + 1] = 255 * b
      img.data[i + 2] = 255 * b
      img.data[i + 3] = 255
    }
  }
  ctx.putImageData(img, 0, 0)

  // upscale smoothly so the shading reads as continuous relief
  const out = document.createElement('canvas')
  out.width = 512
  out.height = 512
  const octx = out.getContext('2d')!
  octx.imageSmoothingEnabled = true
  octx.imageSmoothingQuality = 'high'
  octx.drawImage(canvas, 0, 0, 512, 512)
  return out
}

/** Meters per scene unit, for the scale bar. */
export function cellMetersOf(grid: { cell_meters: number; size: number }): number {
  return grid.cell_meters
}
