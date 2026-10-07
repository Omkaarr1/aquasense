import { useState } from 'react'
import Boot from './components/Boot'
import SearchBox from './components/SearchBox'
import FloodMap from './components/FloodMap'
import SummaryPanel from './components/SummaryPanel'
import ProbabilityChart from './components/ProbabilityChart'
import FactorsPanel from './components/FactorsPanel'
import JevPanel from './components/JevPanel'
import DataQualityPanel from './components/DataQualityPanel'
import { analyze } from './lib/api'
import type { AnalysisResult, GeocodeResult } from './lib/types'

const STEPS = ['Fetching terrain', 'Loading weather & river data', 'Running hydrology model', 'Asking Jev']

const QUICKPICKS: GeocodeResult[] = [
  { id: 1, name: 'Mumbai', latitude: 19.076, longitude: 72.8777, country: 'India', admin1: 'Maharashtra' },
  { id: 2, name: 'Chennai', latitude: 13.0827, longitude: 80.2707, country: 'India', admin1: 'Tamil Nadu' },
  { id: 3, name: 'Patna', latitude: 25.5941, longitude: 85.1376, country: 'India', admin1: 'Bihar' },
  { id: 4, name: 'Bangkok', latitude: 13.7563, longitude: 100.5018, country: 'Thailand', admin1: 'Bangkok' },
]

const PIPELINE = ['rainfall', 'terrain', 'runoff', 'river', 'jev', 'probability']

export default function App() {
  const [booted, setBooted] = useState(false)
  const [result, setResult] = useState<AnalysisResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [step, setStep] = useState(0)
  const [error, setError] = useState('')

  const run = async (loc: GeocodeResult) => {
    setLoading(true)
    setError('')
    setResult(null)
    setStep(0)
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
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      clearInterval(stepper)
      setLoading(false)
    }
  }

  return (
    <>
      {!booted && <Boot onDone={() => setBooted(true)} />}
      <div className={`app${booted ? ' land' : ''}`}>
        <header className="topbar">
          <div className="brand">
            <div className="brand-mark">
              <svg width="22" height="22" viewBox="0 0 64 64" fill="none" stroke="currentColor" strokeWidth="4.5" strokeLinecap="round" strokeLinejoin="round">
                <path d="M32 7C32 7 15 29 15 41a17 17 0 0 0 34 0C49 29 32 7 32 7Z" />
                <path d="M23 42a9 9 0 0 0 18 0" />
              </svg>
            </div>
            <div className="brand-text">
              <h1>AquaSense</h1>
              <span>Real-time flood prediction</span>
            </div>
          </div>
          <div className="search-dock">
            <SearchBox onSelect={run} />
          </div>
        </header>

        {error && <div className="error-banner">{error}</div>}

        {!result && !loading && <EmptyState onPick={run} />}

        {loading && <LoadingState step={step} />}

        {result && (
          <div className="console">
            <div className="span-4" style={{ ['--i' as string]: 0 }}><SummaryPanel a={result} /></div>
            <div className="span-8" style={{ ['--i' as string]: 1 }}><FloodMap a={result} /></div>
            <div className="span-8" style={{ ['--i' as string]: 2 }}><ProbabilityChart a={result} /></div>
            <div className="span-4" style={{ ['--i' as string]: 3 }}><FactorsPanel a={result} /></div>
            <div className="span-7" style={{ ['--i' as string]: 4 }}><JevPanel a={result} /></div>
            <div className="span-5" style={{ ['--i' as string]: 5 }}><DataQualityPanel a={result} /></div>
          </div>
        )}

        <div className="footer-note">
          Probabilities are model estimates driven by a typesafe/jev decision model — not official warnings.
        </div>
      </div>
    </>
  )
}

function EmptyState({ onPick }: { onPick: (loc: GeocodeResult) => void }) {
  return (
    <section className="hero">
      <svg className="hero-contours" viewBox="0 0 480 480" fill="none" aria-hidden="true">
        {[210, 168, 126, 84, 42].map((r, i) => (
          <ellipse
            key={r}
            cx="300"
            cy="190"
            rx={r}
            ry={r * 0.82}
            stroke="rgba(14,116,144,0.16)"
            strokeWidth="1"
            strokeDasharray={i % 2 ? '5 6' : undefined}
            transform={`rotate(${i * 14} 300 190)`}
          />
        ))}
      </svg>
      <h2 className="hero-title">
        Will it <em>flood</em> here?
      </h2>
      <p className="hero-sub">
        AquaSense fuses live rainfall forecasts, terrain elevation, soil saturation and GloFAS river
        discharge into a physical hydrology model — then an iterative <b>typesafe/jev</b> decision loop
        interrogates the evidence to produce a calibrated, explainable flood probability.
      </p>
      <div className="pipeline">
        {PIPELINE.map((p, i) => (
          <span key={p} style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}>
            <span className="pipe-step">{p}</span>
            {i < PIPELINE.length - 1 && <span className="pipe-arrow">→</span>}
          </span>
        ))}
      </div>
      <div className="quickpicks">
        <span className="qp-label">try:</span>
        {QUICKPICKS.map((q) => (
          <button key={q.id} className="qp-btn" onClick={() => onPick(q)}>
            {q.name}
          </button>
        ))}
      </div>
    </section>
  )
}

function LoadingState({ step }: { step: number }) {
  return (
    <section className="panel load-panel">
      <div className="panel-head">
        <span className="panel-index">···</span>
        <h3>Analyzing location</h3>
        <span className="panel-rule" />
        <span className="panel-note">live fetch · jev loop</span>
      </div>
      <div className="water-tube">
        <div className="water-fill" />
      </div>
      <div className="stepper">
        {STEPS.map((s, i) => (
          <div key={s} className={`step ${i < step ? 'done' : i === step ? 'active' : ''}`}>
            {i < step ? <span className="step-check">✓</span>
              : i === step ? <span className="step-spinner" />
              : <span className="step-blank" />}
            {s}
          </div>
        ))}
      </div>
    </section>
  )
}
