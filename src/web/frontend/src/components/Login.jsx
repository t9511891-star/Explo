import { useState } from 'react'
import { createFirstAdmin, login } from '../lib/api'

const inputCls = 'w-full bg-surface border border-ui-border text-white rounded-[6px] px-3 py-2.5 text-[15px] outline-none focus:border-accent disabled:opacity-45 disabled:cursor-not-allowed transition-colors'

export default function Login({ isFirstTime, firstAdminRequired, bgUrl, bgLoaded, onBgLoad, onSuccess }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  async function handleSubmit(e) {
    e.preventDefault()
    setLoading(true)
    setError('')

    try {
      if (firstAdminRequired) {
        if (password !== confirmPassword) throw new Error('Passwords do not match')
        if (password.length < 12) throw new Error('Use a password with at least 12 characters')
        await createFirstAdmin(username, password)
      } else {
        await login(username, password)
      }
      onSuccess()
    } catch (err) {
      setError(err.message || (firstAdminRequired ? 'Could not create the administrator account' : 'Invalid credentials'))
    } finally {
      setLoading(false)
    }
  }

  const creatingAdmin = !!firstAdminRequired

  return (
    <div className="min-h-screen relative overflow-hidden bg-bg flex items-center">
      {bgUrl && (
        <img src={bgUrl} onLoad={onBgLoad}
          className={`absolute inset-0 z-0 w-full h-full object-cover transition-opacity duration-[1500ms] ${bgLoaded ? 'opacity-100' : 'opacity-0'}`}
          style={{ filter: 'brightness(0.45) saturate(1.2)' }} alt="" />
      )}
      <div className="absolute inset-0 z-0 bg-gradient-to-b from-bg/40 via-bg/60 to-bg/85 sm:bg-gradient-to-r sm:from-bg sm:via-bg/80 sm:to-bg/20" />
      <div className="absolute inset-0 z-0 bg-gradient-to-b from-transparent to-accent/8 sm:bg-gradient-to-r sm:from-accent/20 sm:via-accent/8 sm:to-transparent" />
      <div className="relative z-10 w-full px-6 sm:px-0 sm:ml-[8%] sm:max-w-[400px]">
        <div className="text-[11px] tracking-[3px] uppercase text-muted mb-8 font-semibold">explo</div>
        <h1 className="text-[32px] sm:text-[40px] font-bold leading-tight text-white mb-1">
          {creatingAdmin ? 'Create administrator' : (isFirstTime ? "Let's get started" : 'Welcome back')}<span className="text-accent">.</span>
        </h1>
        <p className="text-muted text-[14px] mb-7">
          {creatingAdmin ? 'This account will manage the Explo server and create user accounts.' : (isFirstTime ? 'Sign in to begin setup.' : 'Sign in to continue.')}
        </p>
        <form onSubmit={handleSubmit} className="flex flex-col gap-3">
          <input className={inputCls} type="text" placeholder="Username" value={username}
            onChange={(e) => setUsername(e.target.value)} autoComplete="username" required minLength={3} maxLength={64} />
          <input className={inputCls} type="password" placeholder="Password" value={password}
            onChange={(e) => setPassword(e.target.value)} autoComplete={creatingAdmin ? 'new-password' : 'current-password'}
            required minLength={creatingAdmin ? 12 : undefined} />
          {creatingAdmin && (
            <input className={inputCls} type="password" placeholder="Confirm password" value={confirmPassword}
              onChange={(e) => setConfirmPassword(e.target.value)} autoComplete="new-password" required minLength={12} />
          )}
          {error && <div className="text-danger text-[13px]">{error}</div>}
          <div className="pt-2">
            <button type="submit" disabled={loading || !username.trim() || !password || (creatingAdmin && !confirmPassword)}
              className="rounded-full bg-accent text-black px-8 py-3 text-[13px] font-bold tracking-[2px] uppercase disabled:opacity-45 disabled:cursor-not-allowed transition-opacity">
              {loading ? (creatingAdmin ? 'Creating…' : 'Signing in…') : (creatingAdmin ? 'Create administrator' : 'Sign in')}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
