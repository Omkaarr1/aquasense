export interface GeocodeResult {
  id: number
  name: string
  latitude: number
  longitude: number
  country?: string
  country_code?: string
  admin1?: string
  admin2?: string
  timezone?: string
  population?: number
  elevation?: number
}

export interface HorizonPoint {
  horizon_hours: number
  probability: number
  hazard_rate?: number
  expected_depth: number
  max_depth: number
  affected_area_km2: number
  affected_fraction: number
}

export interface EnsembleOut {
  available: boolean
  members?: number
  source?: string
}

export interface DepthMap {
  horizon_hours: number
  depth: number[][]
}

export interface Grid {
  size: number
  heights: number[][]
  lat_min: number
  lat_max: number
  lon_min: number
  lon_max: number
  cell_meters: number
}

export interface TerrainOut {
  grid: Grid
  flow_dir: number[][]
  low_point: number[][]
  mean_slope: number
  center_elev: number
  min_elev: number
  max_elev: number
  depression_fraction: number
}

export interface WeatherOut {
  rain_24h_mm: number
  rain_forecast_total_mm: number
  rain_max_intensity_mm_h: number
  rain_next_3h_mm: number
  soil_saturation: number
  soil_saturation_source: string
  trend: string
  observed_rain_24h_mm?: number
  impervious_fraction?: number
  built_up_fraction?: number
  built_up_source?: string
}

export interface RiverOut {
  available: boolean
  current_q_m3s: number
  peak_forecast_q_m3s: number
  capacity_utilization: number
  exceedance_probability: number
  return_period_years: number
  hist_days: number
  scale: string
  spate_days: number
}

export interface Factor {
  name: string
  detail: string
  weight: number
}

export interface JevAnswer {
  type: string
  noul?: number
  choice?: string
  score?: number
  confidence?: number
  legend?: Record<string, string>
  probabilities?: Record<string, number>
}

export interface JevStage {
  name: string
  request?: unknown
  response?: unknown
  answers?: Record<string, JevAnswer>
  error?: string
}

export interface JevOut {
  available: boolean
  stages?: JevStage[]
  error?: string
  answers?: Record<string, JevAnswer>
  usage?: { input_tokens?: number; output_tokens?: number }
}

export interface DataQuality {
  name: string
  status: string
  detail?: string
}

export interface AnalysisResult {
  id: string
  created_at: string
  location: {
    name: string
    country?: string
    admin1?: string
    lat: number
    lon: number
    timezone?: string
    population?: number
  }
  terrain: TerrainOut
  weather: WeatherOut
  river: RiverOut
  timeline: HorizonPoint[]
  depth_maps: DepthMap[]
  ensemble: EnsembleOut
  final_probability: number
  severity: string
  mechanism: string
  mechanism_probabilities: Record<string, number>
  expected_onset_hours: number
  confidence: string
  factors: Factor[]
  jev: JevOut
  data_quality: DataQuality[]
}
