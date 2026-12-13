import { useState, useEffect, useRef } from 'react'
import { checkAuth, fetchConfig, fetchSetupStatus, fetchBackgroundArt, logout, changePassword, resetCSRFToken } from './lib/api'
import { clearActivity } from './lib/activity'
import { clearPlaylistCache } from './lib/listenbrainz'
import Login from './components/Login'
import Wizard from './components/Wizard'
import Settings from './components/Settings'
import AdminDashboard from './components/AdminDashboard'
import MusicSearch from './components/MusicSearch'

function PendingSetup({ onLogout }) {
  return (
    <div className="min-h-screen bg-bg flex items-center justify-center px-6">
      <div className="w-full max-w-[440px] rounded-xl border border-ui-border bg-surface p-6">
        <div className="text-[11px] tracking-[3px] uppercase text-muted font-semibold">Explo · account setup</div>
        <h1 className="text-[28px] font-bold text-white mt-3">Your workspace is being prepared<span className="text-accent">.</span></h1>
        <p className="text-[13px] text-muted mt-3">Your administrator still needs to provision your private workspace. Explo will automatically prepare your personal music folders and database; after that, you can configure your integrations here.</p>
        <p className="text-[12px] text-muted mt-5">Please contact your Explo administrator. You can sign out and return later.</p>
        <button type="button" onClick={onLogout} className="mt-4 text-[12px] text-muted hover:text-white">Sign out</button>
      </div>
    </div>
  )
}

function PasswordChange({ onComplete }) {
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  async function submit(e) {
    e.preventDefault()
    if (password !== confirm) {
      setError('The passwords do not match.')
      return
    }
    setLoading(true)
    setError('')
    try {
      await changePassword(password)
      onComplete()
    } catch (err) {
      setError(err.message || 'Could not change password.')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="min-h-screen bg-bg flex items-center justify-center px-6">
      <form onSubmit={submit} className="w-full max-w-[420px] rounded-xl border border-ui-border bg-surface p-6 flex flex-col gap-4">
        <div className="text-[11px] tracking-[3px] uppercase text-muted font-semibold">Explo · account security</div>
        <h1 className="text-[28px] font-bold text-white">Choose a new password<span className="text-accent">.</span></h1>
        <p className="text-[13px] text-muted">Your administrator supplied a temporary password. Change it before continuing.</p>
        <label className="text-[12px] text-muted flex flex-col gap-1.5">
          New password
          <input type="password" autoComplete="new-password" minLength={6} maxLength={72} required value={password} onChange={e => setPassword(e.target.value)} className="w-full bg-bg border border-ui-border text-white rounded-[6px] px-3 py-2.5 outline-none focus:border-accent" />
        </label>
        <label className="text-[12px] text-muted flex flex-col gap-1.5">
          Confirm new password
          <input type="password" autoComplete="new-password" minLength={6} maxLength={72} required value={confirm} onChange={e => setConfirm(e.target.value)} className="w-full bg-bg border border-ui-border text-white rounded-[6px] px-3 py-2.5 outline-none focus:border-accent" />
        </label>
        {error && <p className="text-[12px] text-danger">{error}</p>}
        <button type="submit" disabled={loading || password.length < 6 || password !== confirm} className="rounded-full bg-accent text-black px-6 py-3 text-[12px] font-bold uppercase tracking-wider disabled:opacity-40">
          {loading ? 'Updating…' : 'Update password'}
        </button>
      </form>
    </div>
  )
}

export default function App() {
  const sessionGeneration = useRef(0)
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
      setIsFirstTime(status ? (!!status.first_admin_required || (auth.authenticated && !status.initial_setup_done)) : false)
      setFirstAdminRequired(!!status?.first_admin_required)
      setAuthDisabled(auth.authDisabled)
      setIsAdmin(auth.role === 'admin')
      if (!auth.authenticated) {
        setView('login')
      } else if (auth.mustChangePassword) {
        setView('passwordChange')
      } else if (auth.role === 'admin') {
        setView('adminDashboard')
      } else if (auth.provisioningState !== 'ready') {
        setView('pendingSetup')
      } else {
        loadPersonalConfig(false, sessionGeneration.current)
      }
    })
  }, [])

  async function loadPersonalConfig(animate = false, generation = sessionGeneration.current) {
    const { values, sources } = await fetchConfig()
    if (generation !== sessionGeneration.current) return
    setConfig(values)
    setEnvSources(sources || {})
    fetchBackgroundArt().then(artUrl => {
      if (generation === sessionGeneration.current) {
        setBgUrl(artUrl || null)
        setBgLoaded(false)
      }
    }).catch(() => {})
    const nextView = values.WIZARD_COMPLETE === 'true' ? 'settings' : 'wizard'
    if (animate && nextView === 'wizard') {
      setFadingOut(true)
      setTimeout(() => {
        if (generation === sessionGeneration.current) {
          setView('wizard')
          setFadingOut(false)
        }
      }, 350)
    } else {
      setView(nextView)
    }
  }

  async function handleLoginSuccess() {
    // Account-specific state must never survive a browser-tab account switch.
    sessionGeneration.current += 1
    const generation = sessionGeneration.current
    resetCSRFToken()
    clearActivity()
    clearPlaylistCache()
    setBgUrl(null)
    setBgLoaded(false)
    const [auth, status] = await Promise.all([checkAuth(), fetchSetupStatus()])
    if (generation !== sessionGeneration.current) return
    setIsFirstTime(status ? (!!status.first_admin_required || !status.initial_setup_done) : false)
    setFirstAdminRequired(!!status?.first_admin_required)
    setIsAdmin(auth.role === 'admin')
    if (auth.mustChangePassword) {
      setView('passwordChange')
      return
    }
    if (auth.role === 'admin') {
      setView('adminDashboard')
      return
    }
    if (auth.provisioningState !== 'ready') {
      setView('pendingSetup')
      return
    }
    await loadPersonalConfig(true, generation)
  }

  async function handleLogout() {
    await logout()
    sessionGeneration.current += 1
    resetCSRFToken()
    clearActivity()
    clearPlaylistCache()
    setConfig({})
    setEnvSources({})
    setIsAdmin(false)
    setBgUrl(null)
    setBgLoaded(false)
    setFadingOut(false)
    setIsFirstTime(false)
    const status = await fetchSetupStatus().catch(() => null)
    setFirstAdminRequired(!!status?.first_admin_required)
    setView('login')
  }

  if (view === null) return <div className="min-h-screen bg-bg" />

  if (view === 'login') {
    return <div className={`transition-all duration-300 ${fadingOut ? 'opacity-0 blur-sm' : ''}`}>
      <Login isFirstTime={isFirstTime} firstAdminRequired={firstAdminRequired} bgUrl={bgUrl} bgLoaded={bgLoaded}
        onBgLoad={() => setBgLoaded(true)} onSuccess={handleLoginSuccess} />
    </div>
  }

  if (view === 'passwordChange') {
    return <PasswordChange onComplete={() => setView('login')} />
  }

  if (view === 'adminDashboard') {
    return <AdminDashboard onLogout={handleLogout} />
  }

  if (view === 'pendingSetup') {
    return <PendingSetup onLogout={handleLogout} />
  }


  if (view === 'musicSearch') {
    return <MusicSearch onBack={() => setView('settings')} />
  }

  if (view === 'wizard') {
    return <Wizard config={config} envSources={envSources} bgUrl={bgUrl} bgLoaded={bgLoaded}
      onBgLoad={() => setBgLoaded(true)}
      onComplete={() => loadPersonalConfig(false).then(() => setView('settings'))} />
  }

  return <Settings authDisabled={authDisabled} isAdmin={isAdmin} onWizard={() => setView('wizard')}
    onSearch={() => setView('musicSearch')} onLogout={handleLogout} />
}
