// Runoff flow paths: particles released over the elevation grid and advected
// straight downhill. They are a picture of where the terrain sends water —
// channels show up as converging streaks, basins as places where trails end —
// not a hydrodynamic simulation.

import { bilinear, boxBlur } from './mapRender'
import type { Theme } from './theme'

export interface FlowField {
  n: number
  // Unit downhill direction per cell, in grid space (x = east, y = south).
  ux: number[][]
  uy: number[][]
  // Travel speed per cell, in cells per step.
  speed: number[][]
}

export function buildFlowField(heights: number[][], cellMeters: number): FlowField {
  const n = heights.length
  const cell = cellMeters > 0 ? cellMeters : 50
  const h = boxBlur(heights, 1, 2)
  const make = () => Array.from({ length: n }, () => new Array<number>(n).fill(0))
  const ux = make()
  const uy = make()
  const speed = make()
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      const hW = h[r][Math.max(0, c - 1)]
      const hE = h[r][Math.min(n - 1, c + 1)]
      const hN = h[Math.max(0, r - 1)][c]
      const hS = h[Math.min(n - 1, r + 1)][c]
      const gx = (hE - hW) / (2 * cell)
      const gy = (hS - hN) / (2 * cell)
      const slope = Math.hypot(gx, gy)
      if (slope < 1e-5) continue
      ux[r][c] = -gx / slope
      uy[r][c] = -gy / slope
      speed[r][c] = 0.07 + 0.42 * Math.sqrt(Math.min(slope, 0.25) / 0.25)
    }
  }
  return { n, ux, uy, speed }
}

export const FLOW_COLOR: Record<Theme, string> = {
  dark: 'rgba(207, 250, 254, 0.62)',
  light: 'rgba(14, 116, 144, 0.6)',
}

interface Particle {
  x: number
  y: number
  age: number
  life: number
}

export class FlowParticles {
  private readonly ctx: CanvasRenderingContext2D | null
  private readonly particles: Particle[] = []
  private readonly scale: number
  private readonly canvas: HTMLCanvasElement
  private readonly field: FlowField
  // Trail colour; swap it (and clear) when the theme changes.
  color = FLOW_COLOR.dark

  constructor(canvas: HTMLCanvasElement, field: FlowField, count = 1500) {
    this.canvas = canvas
    this.field = field
    this.ctx = canvas.getContext('2d')
    this.scale = canvas.width / Math.max(1, field.n)
    for (let i = 0; i < count; i++) this.particles.push(this.spawn({ x: 0, y: 0, age: 0, life: 0 }, true))
  }

  private spawn(p: Particle, stagger = false): Particle {
    const n = this.field.n
    p.x = Math.random() * (n - 1)
    p.y = Math.random() * (n - 1)
    p.life = 50 + Math.random() * 90
    p.age = stagger ? Math.random() * p.life : 0
    return p
  }

  clear() {
    this.ctx?.clearRect(0, 0, this.canvas.width, this.canvas.height)
  }

  // Advance every particle one step and draw the new trail segments; older
  // segments fade so each particle leaves a short comet tail.
  step() {
    const ctx = this.ctx
    const { n, ux, uy, speed } = this.field
    if (!ctx || n < 2) return
    const s = this.scale
    const o = s / 2
    ctx.globalCompositeOperation = 'destination-out'
    ctx.fillStyle = 'rgba(0, 0, 0, 0.075)'
    ctx.fillRect(0, 0, this.canvas.width, this.canvas.height)
    ctx.globalCompositeOperation = 'source-over'
    ctx.lineWidth = 1.25
    ctx.lineCap = 'round'
    ctx.strokeStyle = this.color
    ctx.beginPath()
    for (const p of this.particles) {
      const v = bilinear(speed, p.x, p.y)
      if (p.age >= p.life || v < 0.03) {
        this.spawn(p)
        continue
      }
      const dx = bilinear(ux, p.x, p.y)
      const dy = bilinear(uy, p.x, p.y)
      const nx = p.x + dx * v
      const ny = p.y + dy * v
      p.age++
      if (nx < 0 || ny < 0 || nx > n - 1 || ny > n - 1) {
        this.spawn(p)
        continue
      }
      ctx.moveTo(p.x * s + o, p.y * s + o)
      ctx.lineTo(nx * s + o, ny * s + o)
      p.x = nx
      p.y = ny
    }
    ctx.stroke()
  }
}
