// Danger-zone extraction: clusters flood-depth cells into coherent impact
// zones and renders them as circles that appear/grow across horizons.

export interface ZoneGrid {
	lat_min: number
	lat_max: number
	lon_min: number
	lon_max: number
	cell_meters: number
}

export type ZoneSeverity = 'watch' | 'elevated' | 'high' | 'severe'

export interface DangerZone {
	lat: number
	lon: number
	radiusM: number
	maxDepth: number
	areaHa: number
	severity: ZoneSeverity
}

// A cell holds meaningful standing water at 5 cm; the official flood
// threshold (15 cm, matches backend FloodDepthThresholdM) upgrades severity.
export const ZONE_MIN_DEPTH_M = 0.05
export const FLOOD_DEPTH_M = 0.15

export const SEVERITY_STYLE: Record<ZoneSeverity, { color: string; label: string }> = {
	watch: { color: '#f59e0b', label: 'Watch' },
	elevated: { color: '#f97316', label: 'Elevated' },
	high: { color: '#ef4444', label: 'High' },
	severe: { color: '#b91c1c', label: 'Severe' },
}

function severityFor(maxDepth: number): ZoneSeverity {
	if (maxDepth >= 0.6) return 'severe'
	if (maxDepth >= 0.3) return 'high'
	if (maxDepth >= FLOOD_DEPTH_M) return 'elevated'
	return 'watch'
}

// Groups wet cells (depth >= threshold) into 8-connected components and
// summarizes each as a circle: centroid + minimum enclosing radius.
export function extractDangerZones(
	depth: number[][],
	grid: ZoneGrid,
	threshold = ZONE_MIN_DEPTH_M,
): DangerZone[] {
	const n = depth.length
	if (!n || !grid) return []
	const label = new Int32Array(n * n).fill(-1)
	const components: { rs: number[]; cs: number[]; maxD: number }[] = []
	const stack: number[] = []

	for (let r0 = 0; r0 < n; r0++) {
		const row = depth[r0] ?? []
		for (let c0 = 0; c0 < n; c0++) {
			if (label[r0 * n + c0] >= 0 || (row[c0] ?? 0) < threshold) continue
			const id = components.length
			const comp = { rs: [] as number[], cs: [] as number[], maxD: 0 }
			stack.push(r0 * n + c0)
			label[r0 * n + c0] = id
			while (stack.length) {
				const p = stack.pop() as number
				const r = Math.floor(p / n)
				const c = p % n
				const d = (depth[r]?.[c] ?? 0)
				if (d > comp.maxD) comp.maxD = d
				comp.rs.push(r)
				comp.cs.push(c)
				for (let dr = -1; dr <= 1; dr++) {
					for (let dc = -1; dc <= 1; dc++) {
						if (!dr && !dc) continue
						const nr = r + dr
						const nc = c + dc
						if (nr < 0 || nr >= n || nc < 0 || nc >= n) continue
						if (label[nr * n + nc] >= 0) continue
						if ((depth[nr]?.[nc] ?? 0) < threshold) continue
						label[nr * n + nc] = id
						stack.push(nr * n + nc)
					}
				}
			}
			components.push(comp)
		}
	}

	const dLat = (grid.lat_max - grid.lat_min) / n
	const dLon = (grid.lon_max - grid.lon_min) / n
	const cellM = grid.cell_meters > 0 ? grid.cell_meters : dLat * 111320

	const zones: DangerZone[] = []
	for (const comp of components) {
		const cr = comp.rs.reduce((a, b) => a + b, 0) / comp.rs.length
		const cc = comp.cs.reduce((a, b) => a + b, 0) / comp.cs.length
		let radiusCells = 0
		for (let i = 0; i < comp.rs.length; i++) {
			const dist = Math.hypot(comp.rs[i] - cr, comp.cs[i] - cc)
			if (dist > radiusCells) radiusCells = dist
		}
		const radiusM = Math.max(radiusCells * cellM + cellM / 2, cellM)
		zones.push({
			lat: grid.lat_max - (cr + 0.5) * dLat,
			lon: grid.lon_min + (cc + 0.5) * dLon,
			radiusM,
			maxDepth: comp.maxD,
			areaHa: (comp.rs.length * cellM * cellM) / 1e4,
			severity: severityFor(comp.maxD),
		})
	}
	return zones.sort((a, b) => b.maxDepth - a.maxDepth)
}

// Formats a zone tooltip, e.g. "+3h · High · max 42 cm · 1.3 ha".
export function zoneTooltip(z: DangerZone, horizonHours: number): string {
	const cm = Math.round(z.maxDepth * 100)
	const area = z.areaHa >= 1 ? `${z.areaHa.toFixed(1)} ha` : `${Math.round(z.areaHa * 100)} a`
	return `+${Number.isInteger(horizonHours) ? horizonHours : horizonHours.toFixed(1)}h · ${SEVERITY_STYLE[z.severity].label} · max ${cm} cm · ${area}`
}

// River-driven (fluvial) threat: GloFAS discharge can't be rasterized by the
// pluvial model, so we scan the terrain for distinct low-lying clusters and
// mark each as exposed, with exposure scaled by the forecast surge.
export interface FluvialThreat {
	lat: number
	lon: number
	radiusM: number
}

export function fluvialThreatZones(
	lowPoint: number[][],
	grid: ZoneGrid,
	capacityUtilization: number,
	maxZones = 6,
): FluvialThreat[] {
	const n = lowPoint.length
	if (!n || capacityUtilization < 0.8) return []

	// Cluster cells with meaningful depression depth (score > 0.3).
	const label = new Int32Array(n * n).fill(-1)
	const stack: number[] = []
	const clusters: { rs: number[]; cs: number[]; w: number }[] = []
	for (let r0 = 0; r0 < n; r0++) {
		for (let c0 = 0; c0 < n; c0++) {
			if (label[r0 * n + c0] >= 0) continue
			if ((lowPoint[r0]?.[c0] ?? 0) <= 0.3) continue
			const cl = { rs: [] as number[], cs: [] as number[], w: 0 }
			stack.push(r0 * n + c0)
			label[r0 * n + c0] = clusters.length
			while (stack.length) {
				const p = stack.pop() as number
				const r = Math.floor(p / n)
				const c = p % n
				const s = lowPoint[r]?.[c] ?? 0
				cl.rs.push(r)
				cl.cs.push(c)
				cl.w += s
				for (let dr = -1; dr <= 1; dr++) {
					for (let dc = -1; dc <= 1; dc++) {
						if (!dr && !dc) continue
						const nr = r + dr
						const nc = c + dc
						if (nr < 0 || nr >= n || nc < 0 || nc >= n) continue
						if (label[nr * n + nc] >= 0) continue
						if ((lowPoint[nr]?.[nc] ?? 0) <= 0.3) continue
						label[nr * n + nc] = clusters.length
						stack.push(nr * n + nc)
					}
				}
			}
			clusters.push(cl)
		}
	}

	const dLat = (grid.lat_max - grid.lat_min) / n
	const dLon = (grid.lon_max - grid.lon_min) / n
	const cellM = grid.cell_meters > 0 ? grid.cell_meters : dLat * 111320
	const spanM = (grid.lat_max - grid.lat_min) * 111320
	// Exposure radius: physical cluster extent widened by the forecast surge.
	const surge = Math.min(2.5, capacityUtilization)

	return clusters
		.sort((a, b) => b.w - a.w)
		.slice(0, maxZones)
		.map((cl) => {
			const cr = cl.rs.reduce((a, b) => a + b, 0) / cl.rs.length
			const cc = cl.cs.reduce((a, b) => a + b, 0) / cl.rs.length
			let radiusCells = 0
			for (let i = 0; i < cl.rs.length; i++) {
				const dist = Math.hypot(cl.rs[i] - cr, cl.cs[i] - cc)
				if (dist > radiusCells) radiusCells = dist
			}
			const radiusM = Math.min(
				Math.max(radiusCells * cellM + cellM / 2, 2 * cellM) * surge,
				spanM / 2,
			)
			return {
				lat: grid.lat_max - (cr + 0.5) * dLat,
				lon: grid.lon_min + (cc + 0.5) * dLon,
				radiusM,
			}
		})
}
