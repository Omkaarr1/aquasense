import { useEffect, useRef, useState } from 'react'
import SearchBox from './components/SearchBox'
import FloodMap, { type BasemapKind, type InspectInfo } from './components/FloodMap'
import SummaryPanel from './components/SummaryPanel'
import ProbabilityChart from './components/ProbabilityChart'
import FactorsPanel from './components/FactorsPanel'
import JevPanel from './components/JevPanel'
import DataQualityPanel from './components/DataQualityPanel'
import { analyze } from './lib/api'
import type { AnalysisResult, GeocodeResult } from './lib/types'

const STEPS = ['Fetching terrain', 'Loading weather & river data', 'Running hydrology model', 'Asking Jev']
const HORIZONS = [1, 3, 6, 12, 24]

export default function App() {
  const [result, setResult] = useState<AnalysisResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [step, setStep] = useState(0)
  const [error, setError] = useState('')
  const [horizon, setHorizon] = useState(1)
  const [basemap, setBasemap] = useState<BasemapKind>('map')
  const [playing, setPlaying] = useState(false)
  const [inspect, setInspect] = useState<InspectInfo | null>(null)
  const playRef = useRef<number | null>(null)

  // Auto-play: cycle through forecast horizons.
  useEffect(() => {
    if (!playing || !result) return
    playRef.current = window.setInterval(() => {
      setHorizon((h) => {
        const idx = HORIZONS.indexOf(h)
        return HORIZONS[(idx + 1) % HORIZONS.length]
      })
    }, 1600)
    return () => {
      if (playRef.current) window.clearInterval(playRef.current)
    }
  }, [playing, result])

  const run = async (loc: GeocodeResult) => {
    setLoading(true)
    setError('')
    setResult(null)
    setStep(0)
    setPlaying(false)
    const stepper = setInterval(() => setStep((s) => Math.min(s + 1, STEPS.length - 1)), 900)
    try {
      const res = await analyze({
        lat: loc.latitude,
        lon: loc.longitude,
        name: loc.name,
        country: loc.country,
        admin1: loc.admin1,
        population: loc.population,
      })
      setResult(res)
      setStep(STEPS.length)
      setHorizon(pickDefaultHorizon(res))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      clearInterval(stepper)
      setLoading(false)
    }
  }

  return (
    <div className="app">
      <header className="app-header">
        <div className="brand">
          <div className="brand-icon">◍</div>
          <h1>
            AquaSense
            <span>Real-time flood prediction & risk assessment</span>
          </h1>
        </div>
        <div style={{ width: 380 }}>
          <SearchBox onSelect={run} />
        </div>
      </header>

      {error && <div className="error-banner">{error}</div>}

      {!result && !loading && <EmptyState />}

      {loading && <LoadingState step={step} />}

      {result && (
        <div className="main-grid">
          <div>
            <div className="card viewport-card">
              <div className="viewport-toolbar">
                <div className="seg">
                  <button className={basemap === 'map' ? 'active' : ''} onClick={() => setBasemap('map')}>Street map</button>
                  <button className={basemap === 'satellite' ? 'active' : ''} onClick={() => setBasemap('satellite')}>Satellite</button>
                </div>
                <button
                  className={`play-btn${playing ? ' playing' : ''}`}
                  onClick={() => setPlaying(!playing)}
                  aria-label={playing ? 'Pause forecast animation' : 'Play forecast animation'}
                >
                  {playing ? '❚❚' : '▶'} Forecast
                </button>
              </div>
              <div className="canvas-wrap">
                <div className="viewport-canvas">
                  <FloodMap
                    analysis={result} horizon={horizon}
                    basemap={basemap} onInspect={setInspect}
                  />
                </div>

                {/* inspector chip */}
                {inspect && (
                  <div className="inspector-chip">
                    <b>{inspect.cell}</b>
                    <span>{inspect.elevM} m elev</span>
                    {inspect.depthM > 0.004 ? (
                      <span className="chip-depth">water {Math.round(inspect.depthM * 100)} cm</span>
                    ) : (
                      <span>no flooding</span>
                    )}
                  </div>
                )}

                {/* depth legend */}
                <div className="legend">
                  <div className="legend-title">Water depth</div>
                  <div className="legend-gradient" />
                  <div className="legend-ticks">
                    <span>0</span><span>10</span><span>25</span><span>50</span><span>80+ cm</span>
                  </div>
                </div>

                <div className="map-tools">
                  <div className="scale-note">click anywhere to inspect · {Math.round(result.terrain.grid.cell_meters)} m cells</div>
                </div>
              </div>

              <div className="time-slider">
                <input
                  type="range"
                  min={0}
                  max={HORIZONS.length - 1}
                  step={1}
                  value={HORIZONS.indexOf(horizon)}
                  onChange={(e) => { setPlaying(false); setHorizon(HORIZONS[Number(e.target.value)]) }}
                  aria-label="Forecast horizon"
                />
                <div className="slider-labels">
                  {HORIZONS.map((h) => (
                    <span
                      key={h}
                      className={h === horizon ? 'active' : ''}
                      onClick={() => { setPlaying(false); setHorizon(h) }}
                    >
                      +{h}h
                    </span>
                  ))}
                </div>
              </div>
            </div>
            <div style={{ height: 16 }} />
            <ProbabilityChart a={result} />
          </div>

          <div className="sidebar">
            <SummaryPanel a={result} />
            <FactorsPanel a={result} />
            <JevPanel a={result} />
            <DataQualityPanel a={result} />
          </div>
        </div>
      )}

      <div className="footer-note">
        Probabilities are model estimates blended with a typesafe/jev decision model — not official warnings.
      </div>
    </div>
  )
}

function pickDefaultHorizon(res: AnalysisResult): number {
  // jump to the first horizon where flooding becomes likely, else the peak
  const hit = res.timeline.find((t) => t.max_depth >= 0.15)
  return hit?.horizon_hours ?? 1
}

function EmptyState() {
  return (
    <div className="empty-state">
      <div>
        <div style={{ fontSize: 52 }}>🌊</div>
        <h2>Search any place to assess flood risk</h2>
        <p>
          AquaSense fuses live rainfall forecasts, terrain elevation, soil saturation and GloFAS
          river discharge into a physical hydrology model, then asks the <b>typesafe/jev</b> decision
          model to produce a calibrated, explainable flood probability.
        </p>
      </div>
    </div>
  )
}

function LoadingState({ step }: { step: number }) {
  return (
    <div className="empty-state">
      <div>
        <div style={{ fontSize: 44 }}>🛰️</div>
        <h2>Analyzing location…</h2>
        <div className="stepper" style={{ textAlign: 'left', display: 'inline-flex' }}>
          {STEPS.map((s, i) => (
            <div key={s} className={`step ${i < step ? 'done' : i === step ? 'active' : ''}`}>
              {i < step ? <span className="step-check">✓</span>
                : i === step ? <span className="step-spinner" />
                : <span style={{ width: 14 }} />}
              {s}
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
