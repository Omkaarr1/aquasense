// Basemap style for the flood map: OpenFreeMap vector tiles (OpenMapTiles
// schema) drawn in the console's own palette — night or daylight — and kept
// deliberately quiet, so the only saturated colour on screen is the water
// the model predicts. Sentinel-2 imagery and AWS terrain tiles ride along
// as optional raster sources.

import type { ExpressionSpecification, LayerSpecification, Map as MlMap, StyleSpecification } from 'maplibre-gl'
import type { Theme } from './theme'

interface Palette {
  land: string
  green: string
  park: string
  water: string
  waterway: string
  aeroway: string
  building: string
  buildingEdge: string
  roadPath: string
  roadMinor: string
  roadMajor: string
  roadMotorway: string
  rail: string
  boundary: string
  halo: string
  waterText: string
  roadText: string
  placeMinor: string
  placeTown: string
  placeCity: string
  shadeDark: string
  shadeLight: string
  shadeAccent: string
  shadeStrength: number
  // 3D building colour at 0 / 40 / 160 m, and opacity
  tower: [string, string, string]
  towerOpacity: number
  // dimming outside the model domain, and its frame
  mask: string
  maskOpacity: number
  frame: string
}

const PALETTES: Record<Theme, Palette> = {
  dark: {
    land: '#0a131c', green: '#0b1a1b', park: '#0c1d1c', water: '#0e2c44', waterway: '#15405f',
    aeroway: '#14202c', building: '#0f1b27', buildingEdge: '#18283a',
    roadPath: '#121e2a', roadMinor: '#15222f', roadMajor: '#1d2f40', roadMotorway: '#284158',
    rail: '#22364a', boundary: '#24394d', halo: '#060c12',
    waterText: '#4f9fc9', roadText: '#62798c', placeMinor: '#657c8f', placeTown: '#9fb4c5', placeCity: '#c3d3df',
    shadeDark: '#02060a', shadeLight: '#7fb4d6', shadeAccent: '#0b1f30', shadeStrength: 0.5,
    tower: ['#16232f', '#22374a', '#35536e'], towerOpacity: 0.62,
    mask: '#04080d', maskOpacity: 0.5, frame: '#67e8f9',
  },
  light: {
    land: '#eef2f4', green: '#dfeadd', park: '#d5e6d3', water: '#a9d3e8', waterway: '#8fc3de',
    aeroway: '#dde3e8', building: '#dfe5ea', buildingEdge: '#cdd6dd',
    roadPath: '#e2e8ec', roadMinor: '#ffffff', roadMajor: '#ffffff', roadMotorway: '#f6dfae',
    rail: '#b9c5cd', boundary: '#a9b8c2', halo: '#f7fafb',
    waterText: '#2d7fa8', roadText: '#7c8f9b', placeMinor: '#6f8492', placeTown: '#42596a', placeCity: '#1c3142',
    shadeDark: '#5a7388', shadeLight: '#ffffff', shadeAccent: '#8ea3b3', shadeStrength: 0.34,
    tower: ['#e4eaee', '#cfd9e0', '#aebdc9'], towerOpacity: 0.78,
    mask: '#f1f5f7', maskOpacity: 0.62, frame: '#0e7490',
  },
}

const isLine: ExpressionSpecification = ['match', ['geometry-type'], ['LineString', 'MultiLineString'], true, false]
const isPoly: ExpressionSpecification = ['match', ['geometry-type'], ['Polygon', 'MultiPolygon'], true, false]
const name: ExpressionSpecification = ['coalesce', ['get', 'name_en'], ['get', 'name:latin'], ['get', 'name']]

const road = (
  id: string,
  classes: string[],
  color: string,
  minzoom: number,
  width: ExpressionSpecification,
): LayerSpecification => ({
  id,
  type: 'line',
  source: 'openmaptiles',
  'source-layer': 'transportation',
  minzoom,
  filter: ['all', isLine, ['match', ['get', 'class'], classes, true, false]],
  layout: { 'line-cap': 'round', 'line-join': 'round' },
  paint: { 'line-color': color, 'line-width': width },
})

const place = (
  id: string,
  classes: string[],
  size: ExpressionSpecification | number,
  color: string,
  maxzoom: number,
  halo: string,
  bold = false,
): LayerSpecification => ({
  id,
  type: 'symbol',
  source: 'openmaptiles',
  'source-layer': 'place',
  maxzoom,
  filter: ['match', ['get', 'class'], classes, true, false],
  layout: {
    'text-field': name,
    'text-font': [bold ? 'Noto Sans Bold' : 'Noto Sans Regular'],
    'text-size': size,
    'text-transform': 'uppercase',
    'text-letter-spacing': 0.12,
    'text-max-width': 8,
  },
  paint: { 'text-color': color, 'text-halo-color': halo, 'text-halo-width': 1.4 },
})

// Layers below this id are basemap; the flood overlays are inserted before it
// so place and street names always stay readable on top of the water.
export const LABEL_ANCHOR = 'water-name'

export const TERRAIN_TILES = 'https://s3.amazonaws.com/elevation-tiles-prod/terrarium/{z}/{x}/{y}.png'

export function buildStyle(theme: Theme): StyleSpecification {
  const c = PALETTES[theme]
  const dem = {
    type: 'raster-dem' as const,
    tiles: [TERRAIN_TILES],
    tileSize: 256,
    maxzoom: 14,
    encoding: 'terrarium' as const,
    attribution: 'Terrain: Mapzen / AWS',
  }
  return {
    version: 8,
    glyphs: 'https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf',
    sources: {
      openmaptiles: { type: 'vector', url: 'https://tiles.openfreemap.org/planet' },
      // Terrain mesh and hillshade read the same tiles through separate
      // sources, as MapLibre recommends, so one never starves the other.
      'dem-terrain': dem,
      'dem-shade': dem,
      satellite: {
        type: 'raster',
        tiles: ['https://tiles.maps.eox.at/wmts/1.0.0/s2cloudless_3857/default/g/{z}/{y}/{x}.jpg'],
        tileSize: 256,
        maxzoom: 14,
        attribution: 'Sentinel-2 cloudless by EOX (contains modified Copernicus Sentinel data 2016)',
      },
    },
    layers: [
      { id: 'background', type: 'background', paint: { 'background-color': c.land } },
      {
        id: 'landuse-green',
        type: 'fill',
        source: 'openmaptiles',
        'source-layer': 'landcover',
        filter: ['all', isPoly, ['match', ['get', 'class'], ['wood', 'grass', 'farmland', 'wetland'], true, false]],
        paint: { 'fill-color': c.green, 'fill-opacity': 0.9 },
      },
      {
        id: 'landuse-park',
        type: 'fill',
        source: 'openmaptiles',
        'source-layer': 'landuse',
        filter: ['all', isPoly, ['match', ['get', 'class'], ['park', 'cemetery', 'pitch', 'stadium'], true, false]],
        paint: { 'fill-color': c.park },
      },
      {
        id: 'water',
        type: 'fill',
        source: 'openmaptiles',
        'source-layer': 'water',
        filter: ['all', isPoly, ['!=', ['get', 'brunnel'], 'tunnel']],
        paint: { 'fill-color': c.water },
      },
      {
        id: 'waterway',
        type: 'line',
        source: 'openmaptiles',
        'source-layer': 'waterway',
        filter: isLine,
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: {
          'line-color': c.waterway,
          'line-width': ['interpolate', ['exponential', 1.4], ['zoom'], 10, 0.8, 16, 4],
        },
      },
      {
        id: 'aeroway',
        type: 'line',
        source: 'openmaptiles',
        'source-layer': 'aeroway',
        minzoom: 11,
        filter: isLine,
        paint: { 'line-color': c.aeroway, 'line-width': ['interpolate', ['exponential', 1.4], ['zoom'], 11, 1, 16, 14] },
      },
      {
        id: 'building',
        type: 'fill',
        source: 'openmaptiles',
        'source-layer': 'building',
        minzoom: 13,
        paint: { 'fill-color': c.building, 'fill-outline-color': c.buildingEdge },
      },
      road('road-path', ['path', 'track'], c.roadPath, 14, ['interpolate', ['exponential', 1.3], ['zoom'], 14, 0.5, 18, 2]),
      road('road-minor', ['minor', 'service'], c.roadMinor, 12, ['interpolate', ['exponential', 1.5], ['zoom'], 12, 0.4, 14, 1.2, 18, 9]),
      road('road-major', ['primary', 'secondary', 'tertiary', 'trunk'], c.roadMajor, 9, ['interpolate', ['exponential', 1.4], ['zoom'], 9, 0.5, 14, 2.4, 18, 16]),
      road('road-motorway', ['motorway'], c.roadMotorway, 6, ['interpolate', ['exponential', 1.4], ['zoom'], 6, 0.6, 14, 3.4, 18, 20]),
      {
        id: 'rail',
        type: 'line',
        source: 'openmaptiles',
        'source-layer': 'transportation',
        minzoom: 12,
        filter: ['all', isLine, ['==', ['get', 'class'], 'rail']],
        paint: { 'line-color': c.rail, 'line-width': 1, 'line-dasharray': [3, 3] },
      },
      {
        id: 'boundary',
        type: 'line',
        source: 'openmaptiles',
        'source-layer': 'boundary',
        filter: ['<=', ['get', 'admin_level'], 4],
        paint: { 'line-color': c.boundary, 'line-width': 1, 'line-dasharray': [2, 2] },
      },
      {
        id: 'satellite',
        type: 'raster',
        source: 'satellite',
        layout: { visibility: 'none' },
        paint: { 'raster-saturation': -0.25, 'raster-brightness-max': 0.82, 'raster-contrast': 0.08 },
      },
      {
        id: 'hillshade',
        type: 'hillshade',
        source: 'dem-shade',
        paint: {
          'hillshade-exaggeration': c.shadeStrength,
          'hillshade-shadow-color': c.shadeDark,
          'hillshade-highlight-color': c.shadeLight,
          'hillshade-accent-color': c.shadeAccent,
        },
      },
      {
        id: LABEL_ANCHOR,
        type: 'symbol',
        source: 'openmaptiles',
        'source-layer': 'water_name',
        filter: ['!', isLine],
        layout: {
          'text-field': name,
          'text-font': ['Noto Sans Italic'],
          'text-size': 11,
          'text-letter-spacing': 0.08,
          'text-max-width': 6,
        },
        paint: { 'text-color': c.waterText, 'text-halo-color': c.halo, 'text-halo-width': 1.2 },
      },
      {
        id: 'water-name-line',
        type: 'symbol',
        source: 'openmaptiles',
        'source-layer': 'water_name',
        filter: isLine,
        layout: {
          'text-field': name,
          'text-font': ['Noto Sans Italic'],
          'text-size': 11,
          'text-letter-spacing': 0.08,
          'symbol-placement': 'line',
        },
        paint: { 'text-color': c.waterText, 'text-halo-color': c.halo, 'text-halo-width': 1.2 },
      },
      {
        id: 'waterway-name',
        type: 'symbol',
        source: 'openmaptiles',
        'source-layer': 'waterway',
        minzoom: 12,
        filter: isLine,
        layout: {
          'text-field': name,
          'text-font': ['Noto Sans Italic'],
          'text-size': 10.5,
          'symbol-placement': 'line',
          'text-letter-spacing': 0.08,
        },
        paint: { 'text-color': c.waterText, 'text-halo-color': c.halo, 'text-halo-width': 1.2 },
      },
      {
        id: 'road-name',
        type: 'symbol',
        source: 'openmaptiles',
        'source-layer': 'transportation_name',
        minzoom: 13.5,
        filter: isLine,
        layout: {
          'text-field': name,
          'text-font': ['Noto Sans Regular'],
          'text-size': 10,
          'symbol-placement': 'line',
          'symbol-spacing': 380,
          'text-max-angle': 30,
        },
        paint: { 'text-color': c.roadText, 'text-halo-color': c.halo, 'text-halo-width': 1.2 },
      },
      place('place-minor', ['suburb', 'neighbourhood', 'quarter', 'hamlet', 'village'], 9.5, c.placeMinor, 16, c.halo),
      place('place-town', ['town'], 11.5, c.placeTown, 15, c.halo, true),
      place('place-city', ['city'], ['interpolate', ['linear'], ['zoom'], 6, 11, 14, 15], c.placeCity, 15, c.halo, true),
    ],
  }
}

export const BUILDINGS_3D_ID = 'building-3d'

export function buildings3d(theme: Theme): LayerSpecification {
  const c = PALETTES[theme]
  return {
    id: BUILDINGS_3D_ID,
    type: 'fill-extrusion',
    source: 'openmaptiles',
    'source-layer': 'building',
    minzoom: 13,
    paint: {
      'fill-extrusion-color': [
        'interpolate', ['linear'], ['coalesce', ['get', 'render_height'], 6],
        0, c.tower[0],
        40, c.tower[1],
        160, c.tower[2],
      ],
      'fill-extrusion-height': ['coalesce', ['get', 'render_height'], 6],
      'fill-extrusion-base': ['coalesce', ['get', 'render_min_height'], 0],
      'fill-extrusion-opacity': c.towerOpacity,
    },
  }
}

export const domainPaint = (theme: Theme) => {
  const c = PALETTES[theme]
  return { mask: c.mask, maskOpacity: c.maskOpacity, frame: c.frame }
}

// Re-skin a live map in place. Both themes share one layer list, so
// switching is only a matter of pushing the other palette's paint values —
// the camera, sources and overlays stay exactly where they are.
export function applyPalette(map: MlMap, theme: Theme) {
  for (const layer of [...buildStyle(theme).layers, buildings3d(theme)]) {
    if (!map.getLayer(layer.id) || !('paint' in layer) || !layer.paint) continue
    for (const [prop, value] of Object.entries(layer.paint)) {
      map.setPaintProperty(layer.id, prop as Parameters<MlMap['setPaintProperty']>[1], value)
    }
  }
  const d = domainPaint(theme)
  if (map.getLayer('domain-mask')) map.setPaintProperty('domain-mask', 'fill-color', d.mask)
  if (map.getLayer('domain-frame')) map.setPaintProperty('domain-frame', 'line-color', d.frame)
}
