import { lazy, memo, Suspense, useEffect, useRef, useState } from 'react'
import Boot from './components/Boot'
import SearchBox from './components/SearchBox'
import Verdict from './components/Verdict'
import Timeline from './components/Timeline'
import JevPanel from './components/JevPanel'
import { DataSources, Drivers, RainGround, River, TerrainSection } from './components/Insights'
import { analyze } from './lib/api'
import { buildFlowField, FLOW_COLOR, FlowParticles } from './lib/flowField'
import { hourRange, openingHour } from './lib/risk'
import { applyTheme, currentTheme, ThemeContext, useTheme } from './lib/theme'
import type { Theme } from './lib/theme'
import type { AnalysisResult, GeocodeResult } from './lib/types'

// MapLibre is most of the bundle; fetch it only once there is a map to draw.
const FloodMap = lazy(() => import('./components/FloodMap'))

const STEPS = [
  { name: 'Terrain', detail: 'elevation grid · flow directions · depressions' },
  { name: 'Sky & river', detail: 'rain forecast · ensemble · soil · GloFAS discharge' },
  { name: 'Hydrology', detail: 'runoff, ponding and river surge, hour by hour' },
  { name: 'Decision', detail: 'evidence weighed into one probability' },
]

const QUICKPICKS: GeocodeResult[] = [
  { id: 1, name: 'Mumbai', latitude: 19.076, longitude: 72.8777, country: 'India', admin1: 'Maharashtra' },
  { id: 2, name: 'Chennai', latitude: 13.0827, longitude: 80.2707, country: 'India', admin1: 'Tamil Nadu' },
  { id: 3, name: 'Patna', latitude: 25.5941, longitude: 85.1376, country: 'India', admin1: 'Bihar' },
  { id: 4, name: 'Bangkok', latitude: 13.7563, longitude: 100.5018, country: 'Thailand', admin1: 'Bangkok' },
]

const SIGNALS = [
  { k: 'Rain', v: 'Hourly forecast with a multi-member ensemble' },
  { k: 'Terrain', v: 'Elevation grid at ~50 m, flow paths and hollows' },
  { k: 'River', v: 'GloFAS discharge against 90 days of record' },
  { k: 'Decision', v: 'Jev loop reconciles the evidence' },
]

const VerdictM = memo(Verdict)
const DriversM = memo(Drivers)
const RainGroundM = memo(RainGround)
const RiverM = memo(River)
const JevPanelM = memo(JevPanel)
const DataSourcesM = memo(DataSources)

export default function App() {
  const [booted, setBooted] = useState(false)
  const [theme, setTheme] = useState<Theme>(currentTheme)
  const [result, setResult] = useState<AnalysisResult | null>(null)
  const [loading, setLoading] = useState<GeocodeResult | null>(null)
  const [step, setStep] = useState(0)
  const [error, setError] = useState<{ message: string; loc: GeocodeResult } | null>(null)

  const run = async (loc: GeocodeResult) => {
    setLoading(loc)
    setError(null)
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
    } catch (e) {
      setError({ message: e instanceof Error ? e.message : String(e), loc })
    } finally {
      clearInterval(stepper)
      setLoading(null)
    }
  }

  const toggleTheme = () => {
    const next: Theme = theme === 'dark' ? 'light' : 'dark'
    applyTheme(next)
    setTheme(next)
  }

  const idle = !result && !loading

  return (
    <ThemeContext.Provider value={theme}>
      {!booted && <Boot onDone={() => setBooted(true)} />}
      <div className={`app${booted ? ' land' : ''}`}>
        <header className="topbar">
          <a className="brand" href="./" aria-label="AquaSense home">
            <span className="brand-mark">
              <svg width="20" height="20" viewBox="0 0 64 64" fill="none" stroke="currentColor" strokeWidth="5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M32 7C32 7 15 29 15 41a17 17 0 0 0 34 0C49 29 32 7 32 7Z" />
                <path d="M23 42a9 9 0 0 0 18 0" />
              </svg>
            </span>
            <span className="brand-text">
              <b>AquaSense</b>
              <span>Flood intelligence</span>
            </span>
          </a>
          {!idle && (
            <div className="search-dock">
              <SearchBox onSelect={run} />
            </div>
          )}
          <span className="topbar-note">model estimate · not an official warning</span>
          <button
            className="theme-toggle"
            onClick={toggleTheme}
            aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            title={theme === 'dark' ? 'Light theme' : 'Dark theme'}
          >
            {theme === 'dark' ? (
              <svg viewBox="0 0 20 20" width="17" height="17" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" aria-hidden="true">
                <circle cx="10" cy="10" r="3.6" />
                <path d="M10 1.8v2.1M10 16.1v2.1M1.8 10h2.1M16.1 10h2.1M4.2 4.2l1.5 1.5M14.3 14.3l1.5 1.5M4.2 15.8l1.5-1.5M14.3 5.7l1.5-1.5" />
              </svg>
            ) : (
              <svg viewBox="0 0 20 20" width="17" height="17" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" aria-hidden="true">
                <path d="M16.6 12.1A7 7 0 0 1 7.9 3.4a7 7 0 1 0 8.7 8.7Z" />
              </svg>
            )}
          </button>
        </header>

        {error && (
          <div className="error-banner" role="alert">
            <div>
              <b>Could not analyse {error.loc.name}.</b>
              <span>{error.message}</span>
            </div>
            <button onClick={() => run(error.loc)}>Try again</button>
          </div>
        )}

        {idle && <Hero onPick={run} />}
        {loading && <LoadingState step={step} loc={loading} />}
        {result && <Console key={result.id} a={result} />}

        <footer className="footer-note">
          Probabilities are model estimates driven by a typesafe/jev decision model — not official warnings.
        </footer>
      </div>
    </ThemeContext.Provider>
  )
}

function Console({ a }: { a: AnalysisResult }) {
  const [hour, setHour] = useState(() => openingHour(a))
  const [playing, setPlaying] = useState(false)
  const [lo, hi] = hourRange(a.timeline)

  // Playback: sweep the whole window in ~10 s, then loop.
  useEffect(() => {
    if (!playing) return
    const rate = (hi - lo) / 10_000
    let prev = performance.now()
    let raf = 0
    const tick = (now: number) => {
      const dt = Math.min(64, now - prev)
      prev = now
      setHour((h) => (h + dt * rate > hi ? lo : h + dt * rate))
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [playing, lo, hi])

  return (
    <main className="console">
      <div className="stage">
        <VerdictM a={a} />
        <div className="stage-map">
          <Suspense fallback={<div className="map-stage"><div className="map-fallback map-fallback-quiet">Loading map…</div></div>}>
            <FloodMap a={a} hour={hour} />
          </Suspense>
        </div>
      </div>
      <Timeline a={a} hour={hour} playing={playing} onHour={setHour} onPlaying={setPlaying} />
      <div className="insights">
        <DriversM a={a} />
        <RainGroundM a={a} />
        <RiverM a={a} />
        <TerrainSection a={a} hour={hour} />
        <JevPanelM a={a} />
        <DataSourcesM a={a} />
      </div>
    </main>
  )
}

// Ambient backdrop for the landing view: the same runoff-particle renderer
// the map uses, run over a synthetic landscape.
function HeroField() {
  const ref = useRef<HTMLCanvasElement | null>(null)
  const theme = useTheme()
  useEffect(() => {
    const canvas = ref.current
    if (!canvas) return
    const n = 72
    const heights = Array.from({ length: n }, (_, r) =>
      Array.from({ length: n }, (_, c) => {
        const u = c / n
        const v = r / n
        return (
          60 * Math.sin(u * 5.2 + 0.4) * Math.cos(v * 4.1 - 0.7) +
          34 * Math.sin((u + v) * 8.3 + 1.9) +
          22 * Math.cos(u * 13.1 - v * 9.4)
        )
      }),
    )
    const particles = new FlowParticles(canvas, buildFlowField(heights, 12), 900)
    particles.color = FLOW_COLOR[theme]
    particles.clear()
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      for (let i = 0; i < 70; i++) particles.step()
      return
    }
    let raf = 0
    let last = 0
    const tick = (t: number) => {
      raf = requestAnimationFrame(tick)
      if (document.hidden || t - last < 34) return
      last = t
      particles.step()
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [theme])
  return <canvas ref={ref} className="hero-field" width={900} height={900} aria-hidden="true" />
}

function Hero({ onPick }: { onPick: (loc: GeocodeResult) => void }) {
  const [locating, setLocating] = useState(false)
  const [geoError, setGeoError] = useState('')

  const locate = () => {
    if (!navigator.geolocation) {
      setGeoError('This browser does not share its location.')
      return
    }
    setLocating(true)
    setGeoError('')
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        setLocating(false)
        onPick({ id: 0, name: 'My location', latitude: pos.coords.latitude, longitude: pos.coords.longitude })
      },
      () => {
        setLocating(false)
        setGeoError('Location was not shared — search for a place instead.')
      },
      { timeout: 10_000, maximumAge: 300_000 },
    )
  }

  return (
    <section className="hero">
      <HeroField />
      <div className="hero-inner">
        <span className="eyebrow">Real-time flood prediction</span>
        <h1 className="hero-title">
          Will it <em>flood</em> here?
        </h1>
        <p className="hero-sub">
          Pick any place on Earth. AquaSense reads the rain on its way, the shape of the ground and the
          river nearby, then shows you where the water goes — hour by hour, for the next day.
        </p>
        <div className="hero-search">
          <SearchBox onSelect={onPick} autoFocus />
        </div>
        <div className="quickpicks">
          <button className="qp-btn qp-locate" onClick={locate} disabled={locating}>
            <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true"><circle cx="8" cy="8" r="2.4" fill="currentColor" /><circle cx="8" cy="8" r="5.6" fill="none" stroke="currentColor" strokeWidth="1.4" /><path d="M8 0v3M8 13v3M0 8h3M13 8h3" stroke="currentColor" strokeWidth="1.4" /></svg>
            {locating ? 'Locating…' : 'Use my location'}
          </button>
          {QUICKPICKS.map((q) => (
            <button key={q.id} className="qp-btn" onClick={() => onPick(q)}>
              {q.name}
            </button>
          ))}
        </div>
        {geoError && <p className="hero-geo-error" role="status">{geoError}</p>}
        <ul className="signals">
          {SIGNALS.map((s, i) => (
            <li key={s.k}>
              <span>{String(i + 1).padStart(2, '0')}</span>
              <b>{s.k}</b>
              <p>{s.v}</p>
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}

function LoadingState({ step, loc }: { step: number; loc: GeocodeResult }) {
  return (
    <section className="loading" aria-live="polite">
      <div className="sonar" aria-hidden="true">
        <i /><i /><i />
        <span />
      </div>
      <span className="eyebrow">Analysing</span>
      <h2>{loc.name}</h2>
      <p className="loading-coords">
        {loc.latitude.toFixed(3)}°, {loc.longitude.toFixed(3)}°{loc.country ? ` · ${loc.country}` : ''}
      </p>
      <ol className="stepper">
        {STEPS.map((s, i) => (
          <li key={s.name} className={i < step ? 'done' : i === step ? 'active' : ''}>
            <span className="step-mark" />
            <b>{s.name}</b>
            <span>{s.detail}</span>
          </li>
        ))}
      </ol>
    </section>
  )
}
