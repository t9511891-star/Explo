import { useState, useEffect } from 'react'
import { checkAuth, fetchConfig, fetchSetupStatus, fetchBackgroundArt, logout, initializeServerSetup } from './lib/api'
import Login from './components/Login'
import Wizard from './components/Wizard'
import Settings from './components/Settings'

function ServerSetup({ onComplete, bgUrl, bgLoaded, onBgLoad }) {
  const [musicRoot, setMusicRoot] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  async function submit(e) {
    e.preventDefault()
    setLoading(true)
    setError('')
    try {
      await initializeServerSetup(musicRoot.trim())
      await onComplete()
    } catch (err) {
      setError(err.message || 'Server setup failed. Check the allowed music roots and server configuration.')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="min-h-screen relative overflow-hidden bg-bg flex items-center">
      {bgUrl && <img src={bgUrl} onLoad={onBgLoad} className={`absolute inset-0 z-0 w-full h-full object-cover transition-opacity duration-[1500ms] ${bgLoaded ? 'opacity-100' : 'opacity-0'}`} style={{ filter: 'brightness(0.45) saturate(1.2)' }} alt="" />}
      <div className="absolute inset-0 z-0 bg-gradient-to-b from-bg/40 via-bg/60 to-bg/85 sm:bg-gradient-to-r sm:from-bg sm:via-bg/80 sm:to-bg/20" />
      <div className="relative z-10 w-full px-6 sm:px-0 sm:ml-[8%] sm:max-w-[460px]">
        <div className="text-[11px] tracking-[3px] uppercase text-muted mb-8 font-semibold">explo · server setup</div>
        <h1 className="text-[32px] sm:text-[40px] font-bold leading-tight text-white mb-2">Set up your server<span className="text-accent">.</span></h1>
        <p className="text-muted text-[14px] mb-7">Choose the music library directory for this administrator account. It must be inside a music root allowed by the server administrator.</p>
        <form onSubmit={submit} className="flex flex-col gap-3">
          <label className="text-[13px] text-muted" htmlFor="music-root">Music library directory</label>
          <input id="music-root" className="w-full bg-surface border border-ui-border text-white rounded-[6px] px-3 py-2.5 text-[15px] outline-none focus:border-accent" value={musicRoot} onChange={e => setMusicRoot(e.target.value)} placeholder="/music/library" required />
          {error && <div className="text-danger text-[13px]">{error}</div>}
          <div className="pt-2"><button type="submit" disabled={loading || !musicRoot.trim()} className="rounded-full bg-accent text-black px-8 py-3 text-[13px] font-bold tracking-[2px] uppercase disabled:opacity-45">{loading ? 'Preparing server…' : 'Initialize server'}</button></div>
        </form>
      </div>
    </div>
  )
}

export default function App() {
  const [view, setView] = useState(null)
  const [config, setConfig] = useState({})
  const [envSources, setEnvSources] = useState({})
  const [isFirstTime, setIsFirstTime] = useState(false)
  const [firstAdminRequired, setFirstAdminRequired] = useState(false)
  const [bgUrl, setBgUrl] = useState(null)
  const [bgLoaded, setBgLoaded] = useState(false)
  const [fadingOut, setFadingOut] = useState(false)
  const [authDisabled, setAuthDisabled] = useState(false)
  const [isAdmin, setIsAdmin] = useState(false)

  useEffect(() => {
    Promise.all([checkAuth(), fetchSetupStatus()]).then(([auth, status]) => {
      setIsFirstTime(status ? !status.initial_setup_done : false)
      setFirstAdminRequired(!!status?.first_admin_required)
      setAuthDisabled(auth.authDisabled)
      setIsAdmin(auth.role === 'admin')
      if (!auth.authenticated) {
        setView('login')
      } else if (auth.provisioningState !== 'ready') {
        setView('serverSetup')
      } else {
        loadPersonalConfig(false)
      }
    })
    fetchBackgroundArt().then((artUrl) => { if (artUrl) setBgUrl(artUrl) })
  }, [])

  async function loadPersonalConfig(animate = false) {
    const { values, sources } = await fetchConfig()
    setConfig(values)
    setEnvSources(sources || {})
    const nextView = values.WIZARD_COMPLETE === 'true' ? 'settings' : 'wizard'
    if (animate && nextView === 'wizard') {
      setFadingOut(true)
      setTimeout(() => { setView('wizard'); setFadingOut(false) }, 350)
    } else {
      setView(nextView)
    }
  }

  async function handleLoginSuccess() {
    const auth = await checkAuth()
    setIsAdmin(auth.role === 'admin')
    if (auth.provisioningState !== 'ready') {
      setView('serverSetup')
      return
    }
    await loadPersonalConfig(true)
  }

  if (view === null) return <div className="min-h-screen bg-bg" />

  if (view === 'login') {
    return <div className={`transition-all duration-300 ${fadingOut ? 'opacity-0 blur-sm' : ''}`}>
      <Login isFirstTime={isFirstTime} firstAdminRequired={firstAdminRequired} bgUrl={bgUrl} bgLoaded={bgLoaded}
        onBgLoad={() => setBgLoaded(true)} onSuccess={handleLoginSuccess} />
    </div>
  }

  if (view === 'serverSetup') {
    return <ServerSetup bgUrl={bgUrl} bgLoaded={bgLoaded} onBgLoad={() => setBgLoaded(true)}
      onComplete={() => loadPersonalConfig(true)} />
  }

  if (view === 'wizard') {
    return <Wizard config={config} envSources={envSources} bgUrl={bgUrl} bgLoaded={bgLoaded}
      onBgLoad={() => setBgLoaded(true)}
      onComplete={() => loadPersonalConfig(false).then(() => setView('settings'))} />
  }

  return <Settings authDisabled={authDisabled} isAdmin={isAdmin} onWizard={() => setView('wizard')}
    onLogout={() => logout().then(() => setView('login'))} />
}
