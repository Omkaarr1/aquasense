// Canvas renderers for the flood map. The backend supplies coarse 96x96
// grids (depth in meters, low-point score 0..1, elevation in meters); these
// helpers turn them into smooth, high-resolution overlay images:
//
//   renderDepthField   bilinear-interpolated water depth + isoline contours
//   renderHillshade    subtle terrain relief from the elevation grid
//   renderFluvialWash  river-surge exposure over low-lying depressions

const clamp01 = (v: number) => (v < 0 ? 0 : v > 1 ? 1 : v)

// Continuous depth -> color ramp (matches the map legend gradient).
// [depth m, r, g, b, alpha]
const RAMP: [number, number, number, number, number][] = [
  [0.02, 130, 205, 255, 0],
  [0.03, 130, 205, 255, 0.35],
  [0.15, 59, 130, 246, 0.55],
  [0.30, 37, 99, 235, 0.68],
  [0.60, 245, 158, 11, 0.78],
  [1.0, 239, 68, 68, 0.85],
  [1.6, 153, 27, 27, 0.9],
]

function rampColor(m: number): [number, number, number, number] {
  if (m <= RAMP[0][0]) return [0, 0, 0, 0]
  for (let i = 1; i < RAMP.length; i++) {
    if (m <= RAMP[i][0]) {
      const [d0, r0, g0, b0, a0] = RAMP[i - 1]
      const [d1, r1, g1, b1, a1] = RAMP[i]
      const f = (m - d0) / (d1 - d0)
      return [r0 + (r1 - r0) * f, g0 + (g1 - g0) * f, b0 + (b1 - b0) * f, a0 + (a1 - a0) * f]
    }
  }
  const last = RAMP[RAMP.length - 1]
  return [last[1], last[2], last[3], last[4]]
}

// Bilinear sample of an n x n grid at fractional cell coordinates
// (cell centers at integer + 0.5).
function bilinear(grid: number[][], gx: number, gy: number): number {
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

// ---- marching squares -------------------------------------------------------

interface ContourSpec {
  level: number
  color: string
  width: number
  dashed?: boolean
}

const DEPTH_CONTOURS: ContourSpec[] = [
  { level: 0.15, color: 'rgba(37, 99, 235, 0.75)', width: 1.4 },
  { level: 0.3, color: 'rgba(217, 119, 6, 0.8)', width: 1.6 },
  { level: 0.6, color: 'rgba(220, 38, 38, 0.85)', width: 1.8 },
]

function frac(a: number, b: number, t: number): number {
  if (a === b) return 0.5
  return clamp01((t - a) / (b - a))
}

// Draws isolines of `grid` at each spec level onto ctx (canvas is grid
// scaled by `scale` px/cell). Ambiguous saddle cases are resolved with the
// cell-center mean.
function drawContours(
  ctx: CanvasRenderingContext2D,
  grid: number[][],
  scale: number,
  specs: ContourSpec[],
) {
  const n = grid.length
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
          ctx.moveTo(x0 * scale, y0 * scale)
          ctx.lineTo(x1 * scale, y1 * scale)
        }
      }
    }
    ctx.stroke()
  }
  ctx.setLineDash([])
}

// ---- renderers ---------------------------------------------------------------

// Smooth predicted water-depth field with 15/30/60 cm isolines.
// Returns '' when nothing in the grid reaches the 2 cm display threshold.
export function renderDepthField(depth: number[][], scale = 8): string {
  const n = depth.length
  if (!n) return ''
  const size = n * scale
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (!ctx) return ''
  const img = ctx.createImageData(size, size)
  const data = img.data
  let any = false
  for (let py = 0; py < size; py++) {
    const gy = py / scale - 0.5
    for (let px = 0; px < size; px++) {
      const gx = px / scale - 0.5
      const m = bilinear(depth, gx, gy)
      if (m < 0.02) continue
      any = true
      const [r, g, b, a] = rampColor(m)
      const i = (py * size + px) * 4
      data[i] = r
      data[i + 1] = g
      data[i + 2] = b
      data[i + 3] = Math.round(a * 255)
    }
  }
  if (!any) return ''
  ctx.putImageData(img, 0, 0)
  drawContours(ctx, depth, scale, DEPTH_CONTOURS)
  return canvas.toDataURL()
}

// Terrain relief: Lambertian shade, light from NW at 45 degrees. Lit slopes
// brighten, shadowed slopes darken — flat terrain stays untouched.
export function renderHillshade(heights: number[][], cellMeters: number, scale = 4): string {
  const n = heights.length
  if (!n) return ''
  const cell = cellMeters > 0 ? cellMeters : 50
  const shade: number[][] = Array.from({ length: n }, () => new Array<number>(n).fill(0.5))
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      const hL = heights[r]?.[Math.max(0, c - 1)] ?? 0
      const hR = heights[r]?.[Math.min(n - 1, c + 1)] ?? 0
      const hN = heights[Math.max(0, r - 1)]?.[c] ?? 0
      const hS = heights[Math.min(n - 1, r + 1)]?.[c] ?? 0
      const dzdx = (hR - hL) / (2 * cell) // m/m, x = east
      const dzdyN = (hN - hS) / (2 * cell) // m/m, y = north (row 0 = north)
      // surface normal (-dzdx, -dzdyN, 1) . light (-0.5, +0.5, 0.707)
      shade[r][c] = clamp01(0.5 + (0.5 * dzdx - 0.5 * dzdyN) * 12)
    }
  }
  const size = n * scale
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (!ctx) return ''
  const img = ctx.createImageData(size, size)
  const data = img.data
  for (let py = 0; py < size; py++) {
    const gy = py / scale - 0.5
    for (let px = 0; px < size; px++) {
      const gx = px / scale - 0.5
      const v = bilinear(shade, gx, gy)
      const i = (py * size + px) * 4
      if (v > 0.5) {
        data[i] = 255
        data[i + 1] = 255
        data[i + 2] = 255
        data[i + 3] = Math.round((v - 0.5) * 0.5 * 255)
      } else if (v < 0.5) {
        data[i] = 22
        data[i + 1] = 34
        data[i + 2] = 44
        data[i + 3] = Math.round((0.5 - v) * 0.6 * 255)
      }
    }
  }
  ctx.putImageData(img, 0, 0)
  return canvas.toDataURL()
}

// River-surge exposure: a soft red wash over depressions (low-point score),
// opacity scaled by how far the forecast discharge exceeds the bankfull
// reference, with a dashed boundary at the 0.3 exposure threshold.
export function renderFluvialWash(lowPoint: number[][], utilization: number, scale = 8): string {
  const n = lowPoint.length
  if (!n || utilization < 0.8) return ''
  const surge = clamp01((utilization - 0.8) / 1.2)
  const size = n * scale
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (!ctx) return ''
  const img = ctx.createImageData(size, size)
  const data = img.data
  let any = false
  for (let py = 0; py < size; py++) {
    const gy = py / scale - 0.5
    for (let px = 0; px < size; px++) {
      const gx = px / scale - 0.5
      const lp = bilinear(lowPoint, gx, gy)
      const a = surge * Math.pow(lp, 1.5) * 0.26
      if (a < 0.01) continue
      any = true
      const i = (py * size + px) * 4
      data[i] = 220
      data[i + 1] = 38
      data[i + 2] = 38
      data[i + 3] = Math.round(a * 255)
    }
  }
  if (!any) return ''
  ctx.putImageData(img, 0, 0)
  drawContours(ctx, lowPoint, scale, [
    { level: 0.3, color: 'rgba(220, 38, 38, 0.9)', width: 2, dashed: true },
  ])
  return canvas.toDataURL()
}
