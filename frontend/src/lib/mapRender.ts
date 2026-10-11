// Canvas painters for the flood map. The backend supplies coarse 96x96
// grids (depth in meters, low-point score 0..1); these helpers paint them
// into canvases that MapLibre drapes over the terrain as raster sources:
//
//   paintDepth     smooth water-depth field + 15/30/60 cm isolines
//   paintExposure  river-surge exposure over low-lying depressions

import type { Theme } from './theme'

const clamp01 = (v: number) => (v < 0 ? 0 : v > 1 ? 1 : v)

type Stop = [number, number, number, number, number]

// Continuous depth -> color ramp, [depth m, r, g, b, alpha]. On the night
// basemap shallow water glows cyan and deepens through blue and violet into
// a hot rose; the daylight ramp walks the same hues a stop darker so it
// holds up against a pale map.
export const DEPTH_RAMPS: Record<Theme, Stop[]> = {
  dark: [
    [0.02, 103, 232, 249, 0],
    [0.04, 103, 232, 249, 0.42],
    [0.15, 56, 189, 248, 0.66],
    [0.3, 59, 130, 246, 0.78],
    [0.6, 139, 92, 246, 0.85],
    [1.0, 236, 72, 153, 0.9],
    [1.6, 251, 113, 133, 0.94],
  ],
  light: [
    [0.02, 56, 189, 248, 0],
    [0.04, 56, 189, 248, 0.5],
    [0.15, 14, 165, 233, 0.72],
    [0.3, 37, 99, 235, 0.82],
    [0.6, 124, 58, 237, 0.88],
    [1.0, 219, 39, 119, 0.92],
    [1.6, 190, 18, 60, 0.95],
  ],
}

// Legend gradient: the same ramp, laid out on the legend's 0..1 m scale.
export const depthLegendCss = (theme: Theme): string =>
  `linear-gradient(90deg, ${DEPTH_RAMPS[theme].filter(([d]) => d <= 1)
    .map(([d, r, g, b, a]) => `rgba(${r}, ${g}, ${b}, ${Math.max(a, 0.18)}) ${Math.round(d * 100)}%`)
    .join(', ')})`

// Solid ramp colour for a depth, for swatches outside the map.
export function depthSwatch(m: number, theme: Theme): string {
  if (m < 0.02) return 'transparent'
  const ramp = DEPTH_RAMPS[theme]
  let i = 1
  while (i < ramp.length - 1 && m > ramp[i][0]) i++
  const [, r, g, b] = ramp[i]
  return `rgb(${r}, ${g}, ${b})`
}

function rampColor(ramp: Stop[], m: number): [number, number, number, number] {
  if (m <= ramp[0][0]) return [0, 0, 0, 0]
  for (let i = 1; i < ramp.length; i++) {
    if (m <= ramp[i][0]) {
      const [d0, r0, g0, b0, a0] = ramp[i - 1]
      const [d1, r1, g1, b1, a1] = ramp[i]
      const f = (m - d0) / (d1 - d0)
      return [r0 + (r1 - r0) * f, g0 + (g1 - g0) * f, b0 + (b1 - b0) * f, a0 + (a1 - a0) * f]
    }
  }
  const last = ramp[ramp.length - 1]
  return [last[1], last[2], last[3], last[4]]
}

// Bilinear sample of an n x n grid at fractional cell coordinates
// (cell centers at integer + 0.5).
export function bilinear(grid: number[][], gx: number, gy: number): number {
  const n = grid.length
  if (!n) return 0
  const c0 = Math.max(0, Math.min(n - 2, Math.floor(gx)))
  const r0 = Math.max(0, Math.min(n - 2, Math.floor(gy)))
  const fx = Math.min(1, Math.max(0, gx - c0))
  const fy = Math.min(1, Math.max(0, gy - r0))
  const row0 = grid[r0] ?? []
  const row1 = grid[r0 + 1] ?? row0
  const top = (row0[c0] ?? 0) * (1 - fx) + (row0[c0 + 1] ?? 0) * fx
  const bot = (row1[c0] ?? 0) * (1 - fx) + (row1[c0 + 1] ?? 0) * fx
  return top * (1 - fy) + bot * fy
}

// Separable box blur — takes the speckle out of per-cell scores before
// they are painted as a soft field.
export function boxBlur(grid: number[][], radius: number, passes = 1): number[][] {
  const n = grid.length
  let src = grid
  for (let p = 0; p < passes; p++) {
    const tmp = src.map((row) =>
      row.map((_, c) => {
        let s = 0
        let k = 0
        for (let d = -radius; d <= radius; d++) {
          const cc = c + d
          if (cc < 0 || cc >= n) continue
          s += row[cc] ?? 0
          k++
        }
        return s / (k || 1)
      }),
    )
    src = tmp.map((row, r) =>
      row.map((_, c) => {
        let s = 0
        let k = 0
        for (let d = -radius; d <= radius; d++) {
          const rr = r + d
          if (rr < 0 || rr >= n) continue
          s += tmp[rr]?.[c] ?? 0
          k++
        }
        return s / (k || 1)
      }),
    )
  }
  return src
}

// ---- marching squares -------------------------------------------------------

interface ContourSpec {
  level: number
  color: string
  width: number
  dashed?: boolean
}

const DEPTH_CONTOURS: Record<Theme, ContourSpec[]> = {
  dark: [
    { level: 0.15, color: 'rgba(186, 240, 255, 0.85)', width: 1.3 },
    { level: 0.3, color: 'rgba(199, 210, 254, 0.9)', width: 1.5 },
    { level: 0.6, color: 'rgba(255, 228, 240, 0.95)', width: 1.8 },
  ],
  light: [
    { level: 0.15, color: 'rgba(7, 89, 133, 0.8)', width: 1.3 },
    { level: 0.3, color: 'rgba(30, 58, 138, 0.85)', width: 1.5 },
    { level: 0.6, color: 'rgba(112, 26, 117, 0.9)', width: 1.8 },
  ],
}

function frac(a: number, b: number, t: number): number {
  if (a === b) return 0.5
  return clamp01((t - a) / (b - a))
}

// Draws isolines of `grid` at each spec level onto ctx (canvas is grid
// scaled by `scale` px/cell, cell centers at integer + 0.5). Ambiguous
// saddle cases are resolved with the cell-center mean.
function drawContours(
  ctx: CanvasRenderingContext2D,
  grid: number[][],
  scale: number,
  specs: ContourSpec[],
) {
  const n = grid.length
  const o = scale / 2
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  for (const spec of specs) {
    ctx.strokeStyle = spec.color
    ctx.lineWidth = spec.width
    ctx.setLineDash(spec.dashed ? [7, 5] : [])
    ctx.beginPath()
    for (let r = 0; r < n - 1; r++) {
      const row0 = grid[r] ?? []
      const row1 = grid[r + 1] ?? []
      for (let c = 0; c < n - 1; c++) {
        const tl = row0[c] ?? 0
        const tr = row0[c + 1] ?? 0
        const br = row1[c + 1] ?? 0
        const bl = row1[c] ?? 0
        const idx =
          (tl >= spec.level ? 8 : 0) |
          (tr >= spec.level ? 4 : 0) |
          (br >= spec.level ? 2 : 0) |
          (bl >= spec.level ? 1 : 0)
        if (idx === 0 || idx === 15) continue
        const t = spec.level
        // crossing points on the four cell edges (cell coords)
        const top = (): [number, number] => [c + frac(tl, tr, t), r]
        const right = (): [number, number] => [c + 1, r + frac(tr, br, t)]
        const bottom = (): [number, number] => [c + frac(bl, br, t), r + 1]
        const left = (): [number, number] => [c, r + frac(tl, bl, t)]
        let segs: [[number, number], [number, number]][]
        switch (idx) {
          case 1: case 14: segs = [[left(), bottom()]]; break
          case 2: case 13: segs = [[bottom(), right()]]; break
          case 3: case 12: segs = [[left(), right()]]; break
          case 4: case 11: segs = [[top(), right()]]; break
          case 6: case 9: segs = [[top(), bottom()]]; break
          case 7: case 8: segs = [[top(), left()]]; break
          case 5:
            segs = (tl + tr + br + bl) / 4 >= t
              ? [[top(), left()], [right(), bottom()]]
              : [[top(), right()], [left(), bottom()]]
            break
          default: // case 10
            segs = (tl + tr + br + bl) / 4 >= t
              ? [[top(), right()], [left(), bottom()]]
              : [[top(), left()], [right(), bottom()]]
        }
        for (const [[x0, y0], [x1, y1]] of segs) {
          ctx.moveTo(x0 * scale + o, y0 * scale + o)
          ctx.lineTo(x1 * scale + o, y1 * scale + o)
        }
      }
    }
    ctx.stroke()
  }
  ctx.setLineDash([])
}

// ---- painters -----------------------------------------------------------------

// One pixel per grid cell; the browser's own bilinear upscale then does the
// smoothing, which keeps a repaint cheap enough to follow the scrubber.
let cellCanvas: HTMLCanvasElement | null = null

function cellLayer(n: number): CanvasRenderingContext2D | null {
  if (!cellCanvas) cellCanvas = document.createElement('canvas')
  if (cellCanvas.width !== n) {
    cellCanvas.width = n
    cellCanvas.height = n
  }
  return cellCanvas.getContext('2d')
}

function blit(canvas: HTMLCanvasElement, img: ImageData): CanvasRenderingContext2D | null {
  const cell = cellLayer(img.width)
  const ctx = canvas.getContext('2d')
  if (!cell || !ctx || !cellCanvas) return null
  cell.putImageData(img, 0, 0)
  ctx.clearRect(0, 0, canvas.width, canvas.height)
  ctx.imageSmoothingEnabled = true
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(cellCanvas, 0, 0, canvas.width, canvas.height)
  return ctx
}

// Paints the water-depth field with 15/30/60 cm isolines. Returns false
// (and leaves the canvas clear) when nothing reaches the 2 cm display floor.
export function paintDepth(canvas: HTMLCanvasElement, depth: number[][], theme: Theme): boolean {
  const n = depth.length
  const ctx = canvas.getContext('2d')
  if (!ctx) return false
  if (!n) {
    ctx.clearRect(0, 0, canvas.width, canvas.height)
    return false
  }
  const ramp = DEPTH_RAMPS[theme]
  const img = new ImageData(n, n)
  const data = img.data
  let any = false
  for (let r = 0; r < n; r++) {
    const row = depth[r] ?? []
    for (let c = 0; c < n; c++) {
      const m = row[c] ?? 0
      if (m < 0.02) continue
      any = true
      const [cr, cg, cb, ca] = rampColor(ramp, m)
      const i = (r * n + c) * 4
      data[i] = cr
      data[i + 1] = cg
      data[i + 2] = cb
      data[i + 3] = Math.round(ca * 255)
    }
  }
  if (!any) {
    ctx.clearRect(0, 0, canvas.width, canvas.height)
    return false
  }
  const out = blit(canvas, img)
  if (out) drawContours(out, depth, canvas.width / n, DEPTH_CONTOURS[theme])
  return true
}

// River-surge exposure: a soft violet wash over low-lying ground (blurred
// low-point score), opacity scaled by how far the forecast discharge runs
// past 80% of the bankfull reference, with a dashed boundary.
export function paintExposure(canvas: HTMLCanvasElement, lowPoint: number[][], utilization: number, theme: Theme): boolean {
  const n = lowPoint.length
  const ctx = canvas.getContext('2d')
  if (!ctx) return false
  ctx.clearRect(0, 0, canvas.width, canvas.height)
  if (!n || utilization < 0.8) return false
  const surge = 0.45 + 0.55 * clamp01((utilization - 0.8) / 1.2)
  const field = boxBlur(lowPoint, 2, 2)
  const [wr, wg, wb] = theme === 'light' ? [109, 79, 216] : [167, 139, 250]
  const img = new ImageData(n, n)
  const data = img.data
  let any = false
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      const a = surge * clamp01((field[r][c] - 0.18) / 0.5) * 0.5
      if (a < 0.01) continue
      any = true
      const i = (r * n + c) * 4
      data[i] = wr
      data[i + 1] = wg
      data[i + 2] = wb
      data[i + 3] = Math.round(a * 255)
    }
  }
  if (!any) return false
  const out = blit(canvas, img)
  if (out) {
    drawContours(out, field, canvas.width / n, [
      { level: 0.34, color: theme === 'light' ? 'rgba(91, 63, 196, 0.8)' : 'rgba(196, 181, 253, 0.8)', width: 1.4, dashed: true },
    ])
  }
  return true
}
