/**
 * Settings.jsx
 *
 * Main app view after initial setup. Top-level sections:
 * Music Management, Explo, Find Tracks, Repair, Settings, and Logs.
 * Each section fetches its own data directly from the API — no prop-drilling.
 *
 * Sections:
 *   MusicManagement — tenant music catalogue and library browser
 *   HomeSection     — scheduled playlists, manual run, live output (Explo tab)
 *   MusicSearch     — single-track and multi-track search (Find Tracks tab)
 *   ConfigSection   — personal settings, wizard re-run, reset
 *   LogsSection     — full server log viewer
 */

import { Component, useState, useEffect, useCallback, useRef } from 'react'
import {
  fetchConfig, saveConfigValues, resetConfig, saveDiscoveryService,
  saveSchedule, startRun, stopRun, fetchRunStatus, fetchLogs,
  fetchCustomPlaylists, deleteCustomPlaylist,
  saveReplacePlaylist, startMusicCatalogReindex, fetchMusicCatalogReindexStatus,
} from '../lib/api'
import { parseSlogLine, cronToFields } from '../lib/utils'
import { fetchPlaylistTracks, clearPlaylistCache } from '../lib/listenbrainz'
import { motion, AnimatePresence } from 'motion/react'
import { Toggle } from './ui/Toggle'
import { Button, SectionLabel, Panel, LogRow } from './ui/common'
import { PlaylistCard, TracklistDropdown } from './ui/PlaylistCard'
import { ImportModal } from './ui/ImportModal'
import { UpdateNotification } from './ui/UpdateNotification'
import AdminUsers from './AdminUsers'
import MusicSearch from './MusicSearch'
import MusicManagement from './MusicManagement'
import AlbumRepair from './AlbumRepair'
import { addActivity, getActivityEntries, subscribeActivity } from '../lib/activity'

class FindTracksErrorBoundary extends Component {
  state = { error: null }

  static getDerivedStateFromError(error) {
    return { error }
  }

  componentDidCatch(error, info) {
    console.error('Find Tracks page rendering failed', error, info?.componentStack)
  }

  render() {
    if (this.state.error) {
      return <div role="alert" className="m-4 rounded-lg border border-[#8b5555] bg-[#2a1717] p-4 text-[12px] text-[#ffd0d0]">
        <div className="font-semibold">Find Tracks encountered a display error.</div>
        <p className="mt-1 text-[11px] text-[#e7aaaa]">The rest of Explo is still available. The error has been written to the browser console.</p>
        <p className="mt-2 break-words text-[10px] text-[#e7aaaa]">{this.state.error.message || String(this.state.error)}</p>
        <button type="button" onClick={() => this.setState({ error: null })} className="mt-3 rounded-full border border-[#a66] px-3 py-1.5 text-[11px] text-white">Retry Find Tracks</button>
      </div>
    }
    return this.props.children
  }
}

const tabBtnCls = active =>
  `bg-transparent border-none border-b-2 pb-2 px-3.5 text-[13px] leading-none cursor-pointer transition-colors
  ${active ? 'text-accent border-accent' : 'text-muted border-transparent hover:text-white'}`

// ── Home Tab ──────────────────────────────────────────────────────────────────
// Manages scheduled playlists, manual runs, and live run output.
// Fetches its own config on mount to initialise schedule state.

// Streams live run output from /api/ui/run/events
function useSSE({ onLine, onDone }) {
  const abortRef = useRef(null)

  const connect = useCallback(async () => {
    if (abortRef.current) abortRef.current.abort()
    const controller = new AbortController()
    abortRef.current = controller
    try {
      const res = await fetch('/api/ui/run/events', { credentials: 'include', signal: controller.signal })
      if (!res.ok) { onDone(null); return }
      const reader = res.body.getReader()
      const dec = new TextDecoder()
      let buf = ''
      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buf += dec.decode(value, { stream: true })
        const parts = buf.split('\n\n')
        buf = parts.pop()
        for (const part of parts) {
          let ev = '', data = ''
          for (const l of part.split('\n')) {
            if (l.startsWith('event: ')) ev = l.slice(7).trim()
            if (l.startsWith('data: ')) data = l.slice(6)
          }
          if (ev === 'done') { onDone(parseInt(data)); return }
          else if (data) onLine(data)
        }
      }
    } catch (e) {
      if (e.name !== 'AbortError') onDone(null)
    } finally {
      if (abortRef.current === controller) abortRef.current = null
    }
  }, [onLine, onDone])

  const disconnect = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
  }, [])

  return { connect, disconnect }
}

const PLAYLISTS = [
  { value: 'weekly-exploration', name: 'Weekly Exploration', scheduleKey: 'WEEKLY_EXPLORATION_SCHEDULE', flagsKey: 'WEEKLY_EXPLORATION_FLAGS', defaultDay: 2,  defaultHour: 0,  defaultMinute: 15 },
  { value: 'weekly-jams',        name: 'Weekly Jams',        scheduleKey: 'WEEKLY_JAMS_SCHEDULE',        flagsKey: 'WEEKLY_JAMS_FLAGS',        defaultDay: 1,  defaultHour: 0,  defaultMinute: 30 },
  { value: 'daily-jams',         name: 'Daily Jams',         scheduleKey: 'DAILY_JAMS_SCHEDULE',         flagsKey: 'DAILY_JAMS_FLAGS',         defaultDay: -1, defaultHour: 1,  defaultMinute: 15 },
  { value: 'on-repeat',          name: 'On Repeat',          scheduleKey: 'ON_REPEAT_SCHEDULE',          flagsKey: 'ON_REPEAT_FLAGS',          defaultDay: 100, defaultHour: 12, defaultMinute: 0, fixedSchedule: true },
  { value: 'fresh-releases',     name: 'Fresh Releases',     scheduleKey: 'FRESH_RELEASES_SCHEDULE',     flagsKey: 'FRESH_RELEASES_FLAGS',     defaultDay: 3,  defaultHour: 8,  defaultMinute: 30 },
]

const SCHEDULE_DAYS = [
  { value: -2,   label: 'Never',           summary: 'No schedule' },
  { value: -1,   label: 'Every day',       summary: 'Every day' },
  { value: 0,    label: 'Sunday',          summary: 'Every Sunday' },
  { value: 1,    label: 'Monday',          summary: 'Every Monday' },
  { value: 2,    label: 'Tuesday',         summary: 'Every Tuesday' },
  { value: 3,    label: 'Wednesday',       summary: 'Every Wednesday' },
  { value: 4,    label: 'Thursday',        summary: 'Every Thursday' },
  { value: 5,    label: 'Friday',          summary: 'Every Friday' },
  { value: 6,    label: 'Saturday',        summary: 'Every Saturday' },
  { value: 100,  label: 'Monthly (1st)',   summary: 'Every 1st of the month' },
]

const selectCls = 'bg-surface border border-ui-border text-white rounded-[6px] px-2.5 py-1.5 text-[13px] cursor-pointer outline-none focus:border-accent'

function TracklistSlide({ show, slideKey, children }) {
  return (
    <AnimatePresence>
      {show && (
        <motion.div
          key={slideKey}
          initial={{ opacity: 0, height: 0 }}
          animate={{ opacity: 1, height: 'auto' }}
          exit={{ opacity: 0, height: 0 }}
          transition={{ duration: 0.28, ease: 'easeInOut' }}
          style={{ overflow: 'hidden' }}
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>
  )
}

function CustomPlaylistsSection({
  customPlaylists,
  schedules,
  scheduleProps,
  openTracklist,
  setOpenTracklist,
  lbUser,
  onImportedRefresh,
  onSync,
  onRunStarted,
  onDelete,
  showImportModal,
  setShowImportModal,
  refreshTick = 0,
}) {
  return (
    <div className="mt-6">
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <div className="text-[16px] font-bold tracking-tight text-white">Custom Playlists</div>
        <button
          onClick={() => setShowImportModal(true)}
          className="bg-transparent border border-ui-border text-muted rounded-full px-3 py-1 text-[12px] cursor-pointer hover:text-white hover:border-[#444] transition-colors"
        >
          + Import
        </button>
      </div>

      {customPlaylists.length === 0 ? (
        <p className="text-[12px] text-muted mt-3">
          No custom playlists yet. Import one from ListenBrainz, Apple Music or Spotify.
        </p>
      ) : (
        <div className="grid grid-cols-1 min-[420px]:grid-cols-2 min-[720px]:grid-cols-4 gap-3 mt-3">
          {customPlaylists.map((cp, i) => {
            if (!schedules[cp.id]) return null
            return (
              <PlaylistCard
                key={cp.id}
                playlist={{ value: `custom-${cp.color_index ?? i}`, name: cp.name }}
                trackId={cp.id}
                artworkUrl={cp.artwork_url || undefined}
                {...scheduleProps(cp.id)}
                fixedSchedule={cp.source === 'saved_jam'}
                onToggle={cp.source === 'saved_jam' ? undefined : scheduleProps(cp.id).onToggle}
                index={i}
                nextRunText={schedules[cp.id]?.enabled
                  ? SCHEDULE_DAYS.find(d => d.value === schedules[cp.id].day)?.summary ?? 'Every day'
                  : 'Disabled'}
                tracklistOpen={openTracklist === cp.id}
                onTracklistToggle={() => setOpenTracklist(v => v === cp.id ? null : cp.id)}
                sourceUrl={cp.source_url || undefined}
                onDelete={(opts) => onDelete(cp.id, opts)}
                refreshTick={refreshTick}
              />
            )
          })}
        </div>
      )}

      <TracklistSlide show={openTracklist && openTracklist.startsWith('custom-')} slideKey={openTracklist}>
        <TracklistDropdown
          playlist={openTracklist}
          lbUser={null}
          onRun={() => onSync(openTracklist)}
          onRunStarted={onRunStarted}
          refreshTick={refreshTick}
        />
      </TracklistSlide>

      <AnimatePresence>
        {showImportModal && (
          <ImportModal
            onClose={() => setShowImportModal(false)}
            onImported={onImportedRefresh}
            onSync={onSync}
          />
        )}
      </AnimatePresence>
    </div>
  )
}

function HomeSection() {
  const [schedules, setSchedules] = useState(null)
  const [replacePlaylists, setReplacePlaylists] = useState({})
  const [scheduleSaveStatus, setScheduleSaveStatus] = useState({})
  const [lbUser, setLbUser] = useState('')
  const [openTracklist, setOpenTracklist] = useState(null)
  const [customPlaylists, setCustomPlaylists] = useState([])
  const [showImportModal, setShowImportModal] = useState(false)

  const [playlist, setPlaylist] = useState('weekly-exploration')
  const [dlmode, setDlmode] = useState('normal')

  const [running, setRunning] = useState(false)
  const [status, setStatus] = useState('')
  const [logEntries, setLogEntries] = useState(() => getActivityEntries().map(raw => ({ raw, ...parseSlogLine(raw) })))
  const [rawLog, setRawLog] = useState(false)
  const logRef = useRef(null)

  const [refreshTick, setRefreshTick] = useState(0)

  useEffect(() => {
    Promise.all([
      fetchConfig(),
      fetchCustomPlaylists().catch(() => [])
    ]).then(([{ values }, customList]) => {
      setLbUser(values.LISTENBRAINZ_USER || '')
      setCustomPlaylists(customList)

      const rp = {}
      for (const p of PLAYLISTS) {
        rp[p.value] = !(values[p.flagsKey] || '').includes('--replace-playlist=false')
      }
      setReplacePlaylists(rp)

      const s = {}
      for (const p of PLAYLISTS) {
        const cron = values[p.scheduleKey]
        s[p.value] = cron
          ? { enabled: true, editing: false, ...cronToFields(cron) }
          : { enabled: false, day: p.defaultDay, hour: p.defaultHour, minute: p.defaultMinute, editing: false }
      }
      for (const cp of customList) {
        s[cp.id] = cp.schedule
          ? { name: cp.name, enabled: true, editing: false, ...cronToFields(cp.schedule) }
          : cp.flags
            ? { name: cp.name, enabled: true, editing: false, day: -2, hour: 4, minute: 0 }
            : { name: cp.name, enabled: false, day: -1, hour: 4, minute: 0, editing: false }
      }
      setSchedules(s)
    })
  }, [])

  useEffect(() => subscribeActivity(raw => {
    setLogEntries(prev => [...prev, { raw, ...parseSlogLine(raw) }].slice(-500))
  }), [])

  useEffect(() => {
    if (logRef.current) logRef.current.scrollTop = logRef.current.scrollHeight
  }, [logEntries])

  const onLine = useCallback(data => {
    setLogEntries(prev => [...prev, { raw: data, ...parseSlogLine(data) }].slice(-500))
    requestAnimationFrame(() => {
      if (logRef.current) logRef.current.scrollTop = logRef.current.scrollHeight
    })
  }, [])

  const onDone = useCallback(code => {
    setStatus(code === 0 ? 'done ✓' : code === null ? 'error' : `failed (exit ${code})`)
    addActivity(code === 0 ? 'Explo run completed successfully.' : code === null ? 'Explo run output stream disconnected.' : `Explo run failed (exit ${code}).`, code === 0 ? 'INFO' : code === null ? 'WARN' : 'ERROR')
    setRunning(false)
    if (code !== null) {
      clearPlaylistCache()
      setRefreshTick(t => t + 1)
    }
  }, [])

  const { connect, disconnect } = useSSE({ onLine, onDone })

  useEffect(() => {
    fetchRunStatus().then(s => {
      if (s.running) {
        setRunning(true)
        setStatus('running…')
        connect()
      }
    })
    return () => disconnect()
  }, [connect, disconnect])

  const nextRunText = id => {
    const s = schedules[id]
    if (!s?.enabled) return 'Disabled'
    return SCHEDULE_DAYS.find(d => d.value === s.day)?.summary || 'Every day'
  }

  const flashStatus = (id, msg) => {
    setScheduleSaveStatus(prev => ({ ...prev, [id]: msg }))
    if (msg === 'Saved.') setTimeout(() => setScheduleSaveStatus(prev => ({ ...prev, [id]: '' })), 2000)
  }

  const scheduleProps = id => {
    const s = schedules[id]
    return {
      schedule: s,
      scheduleSaveStatus: scheduleSaveStatus[id] || '',
      onToggle: v => {
        setSchedules(prev => ({ ...prev, [id]: { ...prev[id], enabled: v } }))
        addActivity(`Schedule ${v ? 'enabled' : 'disabled'}: ${s.name || id}.`)
        saveSchedule(id, s.name, v, s.day, s.hour, s.minute)
          .then(() => { flashStatus(id, 'Saved.'); addActivity(`Schedule saved: ${s.name || id}.`) })
          .catch(e => { flashStatus(id, 'Error saving.'); addActivity(`Schedule save failed: ${e.message}`, 'ERROR') })
      },
      onToggleEdit: () => setSchedules(prev => ({
        ...prev, [id]: { ...prev[id], editing: !prev[id].editing }
      })),
      onSave: () => {
        saveSchedule(id, s.name, s.enabled, s.day, s.hour, s.minute)
          .then(() => { flashStatus(id, 'Saved.'); addActivity(`Schedule saved: ${s.name || id}.`) })
          .catch(e => { flashStatus(id, 'Error saving.'); addActivity(`Schedule save failed: ${e.message}`, 'ERROR') })
        setSchedules(prev => ({ ...prev, [id]: { ...prev[id], editing: false } }))
      },
      onCancelEdit: () => setSchedules(prev => ({
        ...prev, [id]: { ...prev[id], editing: false }
      })),
      replacePlaylist: replacePlaylists[id] ?? true,
      onReplaceToggle: () => {
        const next = !(replacePlaylists[id] ?? true)
        setReplacePlaylists(prev => ({ ...prev, [id]: next }))
        saveReplacePlaylist(id, s.name, next)
          .then(() => addActivity(`Playlist replacement ${next ? 'enabled' : 'disabled'}: ${s.name || id}.`))
          .catch(e => { setReplacePlaylists(prev => ({ ...prev, [id]: !next })); addActivity(`Playlist setting save failed: ${e.message}`, 'ERROR') })
      },
      onDayChange: day => setSchedules(prev => ({
        ...prev, [id]: { ...prev[id], day }
      })),
      onTimeChange: val => {
        const [h = '00', m = '00'] = val.split(':')
        setSchedules(prev => ({
          ...prev, [id]: { ...prev[id], hour: parseInt(h) || 0, minute: parseInt(m) || 0 }
        }))
      },
    }
  }

  const handleRun = async () => {
    setRunning(true)
    setStatus('running…')
    addActivity(`Manual run requested: ${playlist}.`)
    try {
      await startRun(playlist, dlmode, replacePlaylists[playlist] ?? true)
      addActivity(`Manual run started: ${playlist}.`)
      connect()
    } catch (e) {
      if (e.conflict) { setStatus('already running'); setRunning(false); addActivity('Could not start manual run: another run is already in progress.', 'WARN'); return }
      setStatus('error')
      addActivity(`Manual run failed to start: ${e.message}`, 'ERROR')
      setRunning(false)
    }
  }

  const handleStop = async () => {
    setStatus('stopping…')
    addActivity('Stop requested for the active run.')
    try { await stopRun(); addActivity('Stop request accepted by Explo.') }
    catch (e) { setStatus('error stopping run'); addActivity(`Could not stop run: ${e.message}`, 'ERROR') }
  }

  if (!schedules) return null

  return (
    <div>
      {/* Scheduled Playlists */}
      <div className="mt-6">
        <div className="text-[16px] font-bold tracking-tight text-white mb-3.5">Scheduled Playlists</div>
        <div className="grid grid-cols-1 min-[420px]:grid-cols-2 min-[720px]:grid-cols-4 gap-3 mt-3">
          {PLAYLISTS.map((p, i) => (
            <PlaylistCard
              key={p.value}
              playlist={p}
              {...scheduleProps(p.value)}
              fixedSchedule={!!p.fixedSchedule}
              index={i}
              nextRunText={nextRunText(p.value)}
              tracklistOpen={openTracklist === p.value}
              onTracklistToggle={() => setOpenTracklist(v => v === p.value ? null : p.value)}
              refreshTick={refreshTick}
            />
          ))}
        </div>
        <TracklistSlide show={openTracklist && PLAYLISTS.some(p => p.value === openTracklist)} slideKey={openTracklist}>
          <TracklistDropdown
            lbUser={lbUser}
            playlist={openTracklist}
            refreshTick={refreshTick}
            onRunStarted={() => { setRunning(true); setStatus('running…'); connect() }}
            onRun={async () => {
              await startRun(openTracklist, 'normal', replacePlaylists[playlist] ?? true)
              addActivity(`Playlist run started: ${openTracklist}.`)
              setRunning(true)
              setStatus('running…')
              connect()
            }}
            onSaved={async () => {
              const list = await fetchCustomPlaylists()
              setCustomPlaylists(list)
              const latest = list[list.length - 1]
              if (latest) {
                setSchedules(prev => ({
                  ...prev,
                  [latest.id]: { name: latest.name, enabled: true, editing: false, day: -2, hour: 4, minute: 0 },
                }))
              }
            }}
          />
        </TracklistSlide>
        <p className="text-[12px] text-muted mt-3">Schedule changes take effect after restarting the container.</p>
      </div>

      {/* Custom Playlists */}
      <CustomPlaylistsSection
        customPlaylists={customPlaylists}
        refreshTick={refreshTick}
        schedules={schedules}
        scheduleProps={scheduleProps}
        openTracklist={openTracklist}
        setOpenTracklist={setOpenTracklist}
        lbUser={lbUser}
        showImportModal={showImportModal}
        setShowImportModal={setShowImportModal}
        onImportedRefresh={() => {
          fetchCustomPlaylists().then(list => {
            setCustomPlaylists(list)
            setSchedules(prev => {
              const next = { ...prev }
              for (const cp of list) {
                if (next[cp.id]) continue
                next[cp.id] = cp.schedule
                  ? { enabled: true, editing: false, ...cronToFields(cp.schedule) }
                  : cp.flags
                    ? { enabled: true, editing: false, day: -2, hour: 4, minute: 0 }
                    : { enabled: false, day: -1, hour: 4, minute: 0, editing: false }
              }
              return next
            })
          }).catch(() => {})
          setShowImportModal(false)
        }}
        onRunStarted={() => { setRunning(true); setStatus('running…'); connect() }}
        onSync={async (id) => {
          addActivity(`Playlist sync requested: ${id}.`)
          try {
            await startRun(id, 'normal')
            addActivity(`Playlist sync started: ${id}.`)
            setRunning(true)
            setStatus('running…')
            connect()
          } catch (e) {
            addActivity(`Playlist sync failed to start: ${e.message}`, 'ERROR')
            throw e
          }
        }}
        onDelete={async (id, opts) => {
          addActivity(`Playlist deletion requested: ${id}.`)
          try {
            await deleteCustomPlaylist(id, opts)
            addActivity(`Playlist deleted: ${id}.`)
            setCustomPlaylists(prev => prev.filter(p => p.id !== id))
            setSchedules(prev => { const next = { ...prev }; delete next[id]; return next })
            if (openTracklist === id) setOpenTracklist(null)
          } catch (e) { addActivity(`Playlist deletion failed: ${e.message}`, 'ERROR') }
        }}
      />

      {/* Manual Run */}
      <div className="mt-6">
        <div className="text-[16px] font-bold tracking-tight text-white mb-3.5">Manual Run</div>
        <div className="flex flex-col gap-1.5 mb-3">
          <label className="text-[12px] text-muted">Download mode</label>
          <div className="flex gap-1.5">
            {[
              { value: 'normal', name: 'Normal', desc: "Download only if the track isn't found locally" },
              { value: 'skip',   name: 'Skip',   desc: 'No downloads — builds a playlist from tracks already in your library. Good for testing.' },
            ].map(m => (
              <button
                key={m.value}
                onClick={() => setDlmode(m.value)}
                className={`px-3 py-1.5 text-[12px] rounded-[6px] border bg-well cursor-pointer transition-colors
                  ${dlmode === m.value ? 'border-accent text-accent' : 'border-ui-border text-muted hover:border-[#404040] hover:text-white'}`}
              >
                {m.name}
              </button>
            ))}
          </div>
          <p className="text-[11px] text-muted">
            {({ normal: "Download only if the track isn't found locally", skip: 'No downloads — builds a playlist from tracks already in your library. Good for testing.' })[dlmode]}
          </p>
        </div>
        <div className="flex gap-2.5 items-center flex-wrap mb-2.5">
          <label className="text-[12px] text-muted">Playlist</label>
          <select className={selectCls} value={playlist} onChange={e => setPlaylist(e.target.value)}>
            {PLAYLISTS.map(p => <option key={p.value} value={p.value}>{p.name}</option>)}
            {customPlaylists.length > 0 && <option disabled>---</option>}
            {customPlaylists.map(cp => <option key={cp.id} value={cp.id}>{cp.name}</option>)}
          </select>
        </div>
        <div className="flex gap-2.5 items-center">
          <Button onClick={handleRun} disabled={running}>▶ Run</Button>
          {running && (
            <button
              onClick={handleStop}
              className="bg-transparent border border-danger text-danger rounded-[6px] px-[18px] py-[7px] text-[13px] cursor-pointer hover:bg-danger hover:text-white transition-colors"
            >
              ■ Stop
            </button>
          )}
          <span className="text-[12px] text-muted">{status}</span>
        </div>
      </div>

      {/* Output */}
      <div className="mt-6">
        <div className="flex items-center justify-between mb-3.5">
          <SectionLabel className="">Output</SectionLabel>
          <label className="flex items-center gap-1.5 text-[12px] text-muted cursor-pointer">
            <input type="checkbox" checked={rawLog} onChange={e => setRawLog(e.target.checked)} /> Raw
          </label>
        </div>
        <Panel ref={logRef} className="w-full h-[300px]">
          {logEntries.map((e, i) => (
            rawLog
              ? <div key={i} className="font-mono text-[11px] text-accent whitespace-pre-wrap break-all py-px">{e.raw}</div>
              : <LogRow key={i} entry={e} />
          ))}
        </Panel>
      </div>
    </div>
  )
}

// ── Music Storage settings ────────────────────────────────────────────────────
// New downloads use the fixed non-curated artist/album structure.


function DownloadPathSection() {
  return (
    <div className="mt-6">
      <SectionLabel>Music storage</SectionLabel>
      <div className="mt-3 rounded-[8px] border border-ui-border p-3.5">
        <p className="text-[13px] text-white">New downloads are organised automatically</p>
        <p className="mt-1 text-[11px] text-muted">Unreviewed music is stored in non-curated/Artist/Album. Curated music will live in curated/Artist/Album. Missing album information is handled by storing the track directly in its artist folder. Playlist names never affect file locations.</p>
      </div>
      <div className="mt-4 rounded-[8px] border border-ui-border p-3.5">
        <p className="text-[13px] text-white">Automatic metadata handling</p>
        <p className="mt-1 text-[11px] text-muted">MusicBrainz fills in metadata that is missing from YouTube Music without replacing information already supplied. Apple Music album names are automatically cleaned of release suffixes such as EP and Single.</p>
      </div>
    </div>
  )
}

function DiscoveryProviderSection() {
  const [service, setService] = useState('listenbrainz')
  const [loaded, setLoaded] = useState(false)
  const [status, setStatus] = useState('')

  useEffect(() => {
    fetchConfig().then(({ values }) => {
      setService(values.DISCOVERY_SERVICE || 'listenbrainz')
      setLoaded(true)
    }).catch(() => setLoaded(true))
  }, [])

  const handleChange = async (next) => {
    const previous = service
    setService(next)
    setStatus('Saving…')
    try {
      await saveDiscoveryService(next)
      addActivity(`Discovery provider changed to ${next === 'ytmusic' ? 'YouTube Music' : 'ListenBrainz'}.`)
      setStatus('Saved. The next playlist run will use this provider; no restart is needed.')
    } catch (e) {
      setService(previous)
      addActivity(`Discovery provider change failed: ${e.message}`, 'ERROR')
      setStatus('Could not save this setting.')
    }
  }

  if (!loaded) return null
  return (
    <div className="mt-6">
      <SectionLabel>Music discovery</SectionLabel>
      <div className="mt-3 flex flex-col gap-2">
        <label className="text-[13px] text-white" htmlFor="discovery-provider">Recommendation source</label>
        <select
          id="discovery-provider"
          className={selectCls}
          value={service}
          onChange={e => handleChange(e.target.value)}
        >
          <option value="listenbrainz">ListenBrainz (recommended default)</option>
          <option value="ytmusic">YouTube Music</option>
        </select>
        <p className="text-[11px] text-muted">
          Choose where Explo gets music recommendations. This does not change your download services.
          {service === 'ytmusic' ? ' YouTube Music requires browser authentication saved in your private account configuration. If it is not connected, rerun the setup wizard from Settings and use its Setup guide.' : ''}
        </p>
        {status && <p className="text-[11px] text-muted" role="status">{status}</p>}
      </div>
    </div>
  )
}

// ── Config Tab ────────────────────────────────────────────────────────────────
//
// Typed personal settings, wizard re-run and reset actions.
// Fetches its own raw config text from the API.

const SETTINGS_GROUPS = [
  {
    title: 'Discovery and recommendations',
    description: 'Control recommendation sources and how new music is selected.',
    fields: [
      { key: 'LISTENBRAINZ_USER', label: 'ListenBrainz username', type: 'text' },
      { key: 'LISTENBRAINZ_USER_TOKEN', label: 'ListenBrainz user token', type: 'password', secret: true },
      { key: 'LISTENBRAINZ_DISCOVERY', label: 'ListenBrainz discovery mode', type: 'select', defaultValue: 'playlist', options: [['playlist', 'Playlist recommendations'], ['api', 'Recommendation API']] },
      { key: 'ARTIST_BLACKLIST', label: 'Artist blacklist', type: 'text', hint: 'Comma-separated artist names to exclude.' },
      { key: 'SINGLE_ARTIST', label: 'Prefer one artist per playlist', type: 'checkbox', defaultValue: 'true' },
      { key: 'FRESH_RELEASES_DAYS', label: 'Fresh release age limit (days)', type: 'number', defaultValue: '30' },
      { key: 'FRESH_RELEASES_MAX_RELEASES', label: 'Maximum fresh releases', type: 'number', defaultValue: '8', hint: 'Set to 0 for no limit.' },
      { key: 'COVER_ART_SIZE', label: 'ListenBrainz cover art size', type: 'select', defaultValue: '250', options: [['250', '250 px'], ['500', '500 px'], ['1200', '1200 px']] },
      { key: 'YTMUSIC_HOME_ROWS', label: 'YouTube Music home rows', type: 'number', defaultValue: '5' },
      { key: 'YTMUSIC_DUTCH_FILTER', label: 'YouTube Music Dutch content filter', type: 'select', defaultValue: 'off', options: [['off', 'Off'], ['language', 'Language'], ['artists', 'Artists'], ['both', 'Language and artists']] },
    ],
  },
  {
    title: 'Media server',
    description: 'Update the connection Explo uses for library matching, playlist management and library refreshes.',
    fields: [
      { key: 'EXPLO_SYSTEM', label: 'Required media server integration', type: 'select', defaultValue: 'subsonic', options: [['subsonic', 'Navidrome / Subsonic'], ['jellyfin', 'Jellyfin'], ['emby', 'Emby'], ['plex', 'Plex'], ['mpd', 'MPD']] },
      { key: 'SYSTEM_URL', label: 'Media server URL', type: 'url' },
      { key: 'LIBRARY_NAME', label: 'Library name', type: 'text', defaultValue: 'Explo' },
      { key: 'SYSTEM_AUTH_METHOD', label: 'Authentication method', type: 'select', defaultValue: 'password', options: [['password', 'Username and password'], ['apikey', 'API key']] },
      { key: 'SYSTEM_USERNAME', label: 'Media server username', type: 'text' },
      { key: 'SYSTEM_PASSWORD', label: 'Media server password', type: 'password', secret: true },
      { key: 'API_KEY', label: 'Media server API key', type: 'password', secret: true },
      { key: 'ADMIN_SYSTEM_AUTH_METHOD', label: 'Library administrator authentication', type: 'select', defaultValue: 'password', options: [['password', 'Username and password'], ['apikey', 'API key']] },
      { key: 'ADMIN_SYSTEM_USERNAME', label: 'Library administrator username', type: 'text' },
      { key: 'ADMIN_SYSTEM_PASSWORD', label: 'Library administrator password', type: 'password', secret: true },
      { key: 'ADMIN_API_KEY', label: 'Library administrator API key', type: 'password', secret: true },
      { key: 'SLEEP', label: 'Library scan wait (minutes)', type: 'number', defaultValue: '2', hint: 'Fallback wait after a scan is requested.' },
      { key: 'PUBLIC_PLAYLIST', label: 'Create public playlists', type: 'checkbox', defaultValue: 'false' },
      { key: 'SUBSONIC_VERSION', label: 'Subsonic API version', type: 'text', defaultValue: '1.16.1' },
      { key: 'CLIENT', label: 'Subsonic client identifier', type: 'text', defaultValue: 'explo' },
      { key: 'CLIENT_ID', label: 'Media client identifier', type: 'text', defaultValue: 'explo' },
      { key: 'CLIENT_HTTP_TIMEOUT', label: 'Media server request timeout (seconds)', type: 'number', defaultValue: '10' },
      { key: 'PLAYLISTNAME_FORMAT', label: 'Playlist name date format', type: 'select', defaultValue: 'week', options: [['week', 'Year and week'], ['date', 'Calendar date']] },
    ],
  },
  {
    title: 'Download providers',
    description: 'Choose download services and adjust their connection and download behaviour.',
    fields: [
      { key: 'DOWNLOAD_SERVICES', label: 'Enabled download services', type: 'services', defaultValue: 'youtube' },
      { key: 'YOUTUBE_API_KEY', label: 'YouTube Data API key', type: 'password', secret: true },
      { key: 'TRACK_EXTENSION', label: 'Downloaded audio format', type: 'select', defaultValue: 'mp3', options: [['mp3', 'MP3'], ['flac', 'FLAC'], ['opus', 'Opus'], ['m4a', 'M4A']] },
      { key: 'FILTER_LIST', label: 'Search result filters', type: 'text', defaultValue: 'live,remix,instrumental,extended,clean,acapella', hint: 'Comma-separated terms used to exclude unwanted recordings, such as live or remix.' },
      { key: 'EMBED_COVER_ART', label: 'Embed album artwork in audio files', type: 'checkbox', defaultValue: 'true' },
      { key: 'DOWNLOAD_LIMITER', label: 'Concurrent download limit', type: 'number', defaultValue: '1' },
      { key: 'SLSKD_URL', label: 'Slskd URL', type: 'url' },
      { key: 'SLSKD_API_KEY', label: 'Slskd API key', type: 'password', secret: true },
      { key: 'SLSKD_RETRY', label: 'Slskd search retries', type: 'number', defaultValue: '5' },
      { key: 'SLSKD_DL_ATTEMPTS', label: 'Slskd download attempts', type: 'number', defaultValue: '3' },
      { key: 'SLSKD_TIMEOUT', label: 'Slskd timeout (minutes)', type: 'number', defaultValue: '20' },
      { key: 'SLSKD_MONITOR_INTERVAL', label: 'Slskd monitor interval (minutes)', type: 'number', defaultValue: '1' },
      { key: 'SLSKD_STALL_DURATION', label: 'Slskd stall timeout (minutes)', type: 'number', defaultValue: '15' },
      { key: 'SLSKD_MONITOR_MAX_DURATION', label: 'Slskd maximum monitor duration (minutes)', type: 'number', defaultValue: '120' },
      { key: 'RENAME_TRACK', label: 'Rename Soulseek downloads to title and artist', type: 'checkbox', defaultValue: 'false' },
      { key: 'SLSKD_OVERWRITE_METADATA', label: 'Overwrite metadata when migrating Soulseek downloads', type: 'checkbox', defaultValue: 'false' },
      { key: 'SLSKD_KEEP_PERMISSIONS', label: 'Preserve Soulseek download file permissions', type: 'checkbox', defaultValue: 'true' },
      { key: 'LIDARR_URL', label: 'Lidarr URL', type: 'url' },
      { key: 'LIDARR_API_KEY', label: 'Lidarr API key', type: 'password', secret: true },
      { key: 'LIDARR_ROOT_FOLDER', label: 'Lidarr root folder', type: 'text', defaultValue: 'Music' },
      { key: 'LIDARR_RETRY', label: 'Lidarr search retries', type: 'number', defaultValue: '8' },
      { key: 'LIDARR_TIMEOUT', label: 'Lidarr timeout (minutes)', type: 'number', defaultValue: '20' },
      { key: 'LIDARR_MONITOR_INTERVAL', label: 'Lidarr monitor interval (minutes)', type: 'number', defaultValue: '1' },
      { key: 'LIDARR_STALL_DURATION', label: 'Lidarr stall timeout (minutes)', type: 'number', defaultValue: '20' },
      { key: 'LIDARR_MONITOR_MAX_DURATION', label: 'Lidarr maximum monitor duration (minutes)', type: 'number', defaultValue: '120' },
      { key: 'LIDARR_KEEP_PERMISSIONS', label: 'Preserve Lidarr download file permissions', type: 'checkbox', defaultValue: 'true' },
    ],
  },
  {
    title: 'Library matching and file quality',
    description: 'Tune how Explo identifies existing recordings and handles Soulseek file quality.',
    fields: [
      { key: 'ENRICH_TRACK_METADATA', label: 'Enrich downloaded tracks with MusicBrainz metadata', type: 'checkbox', defaultValue: 'false', hint: 'The manual YouTube Music search flow always runs its full metadata enrichment pipeline.' },
      { key: 'SUFFIX_REMOVAL', label: 'Title suffixes to remove', type: 'text', hint: 'Comma-separated suffixes removed during title matching.' },
      { key: 'TRACK_MATCH_SCORE', label: 'Minimum library match score', type: 'number', defaultValue: '60' },
      { key: 'EXTENSIONS', label: 'Accepted Soulseek file extensions', type: 'text', defaultValue: 'flac,mp3' },
      { key: 'MIN_BIT_DEPTH', label: 'Minimum bit depth', type: 'number', defaultValue: '8' },
      { key: 'MIN_BITRATE', label: 'Minimum bitrate (kbps)', type: 'number', defaultValue: '256' },
      { key: 'FOLDER_REPAIR_EXCLUSIONS', label: 'Folder repair exclusions', type: 'text', hint: 'Comma-separated paths relative to your music root, such as curated/Artist/Live Recordings. Excluded folders are left untouched by Folder Structure Repair.' },
    ],
  },
  {
    title: 'Notifications',
    description: 'Configure optional notifications. Credentials are write-only and are never shown after saving.',
    fields: [
      { key: 'MATRIX_HOMESERVER_URL', label: 'Matrix homeserver URL', type: 'url' },
      { key: 'MATRIX_USERID', label: 'Matrix user ID', type: 'text' },
      { key: 'MATRIX_ROOMID', label: 'Matrix room ID', type: 'text' },
      { key: 'MATRIX_ACCESSTOKEN', label: 'Matrix access token', type: 'password', secret: true },
      { key: 'DISCORD_BOT_TOKEN', label: 'Discord bot token', type: 'password', secret: true },
      { key: 'DISCORD_CHANNEL_ID', label: 'Discord channel IDs', type: 'text', hint: 'Comma-separated channel IDs.' },
      { key: 'HTTP_RECEIVER', label: 'HTTP notification receiver URLs', type: 'password', secret: true, hint: 'Comma-separated receiver URLs.' },
    ],
  },
]

function SettingsField({ field, system, value, configured, clearRequested, onChange, onClear }) {
  const inputClass = 'mt-1.5 w-full rounded-[6px] border border-ui-border bg-well px-3 py-2.5 text-[13px] text-white outline-none focus:border-accent'
  const apiKeySupported = ['jellyfin', 'emby', 'plex'].includes(system)
  const selectableAuthMethod = system === 'emby' || system === 'plex'
  const adminCredentialsSupported = selectableAuthMethod || system === 'subsonic'
  if (field.key === 'SYSTEM_AUTH_METHOD' && !selectableAuthMethod) return null
  if (field.key === 'API_KEY' && !apiKeySupported) return null
  if (field.key === 'ADMIN_API_KEY' && !selectableAuthMethod) return null
  if (field.key.startsWith('ADMIN_SYSTEM_') && !adminCredentialsSupported) return null
  if (field.key === 'SYSTEM_PASSWORD' && (system === 'jellyfin' || system === 'mpd')) return null
  if (field.key === 'SYSTEM_USERNAME' && system === 'mpd') return null
  const options = field.key === 'ADMIN_SYSTEM_AUTH_METHOD' && system === 'subsonic'
    ? [['password', 'Username and password']]
    : field.options
  const current = field.key === 'ADMIN_SYSTEM_AUTH_METHOD' && system === 'subsonic'
    ? 'password'
    : (value ?? field.defaultValue ?? '')
  return (
    <label className="block min-w-0 text-[12px] text-muted">
      <span className="block text-white">{field.label}</span>
      {field.type === 'select' ? (
        <select className={inputClass} value={current} onChange={event => onChange(field.key, event.target.value)}>
          {(options || []).map(([option, label]) => <option key={option} value={option}>{label}</option>)}
        </select>
      ) : field.type === 'checkbox' ? (
        <span className="mt-2 flex items-center gap-2">
          <input type="checkbox" checked={current === 'true'} onChange={event => onChange(field.key, event.target.checked ? 'true' : 'false')} className="accent-[#1ed760]" />
          <span>{current === 'true' ? 'Enabled' : 'Disabled'}</span>
        </span>
      ) : field.type === 'services' ? (
        <span className="mt-2 flex flex-wrap gap-x-4 gap-y-2">
          {['youtube', 'slskd', 'lidarr'].map(service => {
            const selected = String(current).split(',').map(item => item.trim()).includes(service)
            return <span key={service} className="inline-flex items-center gap-1.5">
              <input type="checkbox" checked={selected} onChange={event => {
                const next = new Set(String(current).split(',').map(item => item.trim()).filter(Boolean))
                if (event.target.checked) next.add(service)
                else next.delete(service)
                onChange(field.key, ['youtube', 'slskd', 'lidarr'].filter(item => next.has(item)).join(','))
              }} className="accent-[#1ed760]" />
              <span className="capitalize">{service === 'slskd' ? 'Soulseek (Slskd)' : service}</span>
            </span>
          })}
        </span>
      ) : (
        <span className="block">
          <input
            type={field.type === 'password' ? 'password' : field.type}
            className={inputClass}
            value={current}
            placeholder={field.secret ? (configured ? 'Saved — leave blank to keep current' : 'Not configured') : (field.placeholder || '')}
            onChange={event => onChange(field.key, event.target.value)}
            autoComplete={field.secret ? 'new-password' : 'off'}
          />
          {field.secret && configured && (
            <button type="button" onClick={() => onClear(field.key)} className="mt-1 text-[10px] text-[#c98b8b] hover:text-[#efaaaa]">
              {clearRequested ? 'Credential will be cleared when saved' : 'Clear saved credential'}
            </button>
          )}
        </span>
      )}
      {field.hint && <span className="mt-1 block text-[10px] text-[#777]">{field.hint}</span>}
      {field.secret && configured && !clearRequested && <span className="mt-1 block text-[10px] text-[#777]">A credential is saved. Its value is never displayed.</span>}
    </label>
  )
}

function CatalogReindexSection({ enabled }) {
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [confirmation, setConfirmation] = useState('')
  const [busy, setBusy] = useState(false)
  const [status, setStatus] = useState(null)
  const [error, setError] = useState('')

  const loadStatus = useCallback(async () => {
    try {
      const result = await fetchMusicCatalogReindexStatus()
      setStatus(result.reindex || null)
    } catch (e) {
      setError(e.message || 'Could not read reindex status')
    }
  }, [])

  useEffect(() => { if (enabled) loadStatus() }, [enabled, loadStatus])
  useEffect(() => {
    if (!status || !['preparing', 'backing-up', 'rebuilding'].includes(status.status)) return
    const timer = setTimeout(loadStatus, 2000)
    return () => clearTimeout(timer)
  }, [status, loadStatus])

  const start = async () => {
    if (busy || confirmation !== 'REINDEX') return
    setBusy(true); setError('')
    try {
      await startMusicCatalogReindex()
      setConfirmOpen(false); setConfirmation('')
      await loadStatus()
      addActivity('Full music catalogue reindex started.', 'WARN')
    } catch (e) {
      setError(e.message || 'Could not start catalogue reindex')
      addActivity('Full music catalogue reindex could not start: ' + (e.message || 'unknown error'), 'ERROR')
    } finally { setBusy(false) }
  }

  if (!enabled) return null
  return (
    <section className="mt-7 rounded-xl border border-red-500/25 bg-red-950/10 p-4">
      <SectionLabel>Database maintenance</SectionLabel>
      <h3 className="mt-2 text-sm font-semibold text-white">Rebuild music catalogue from audio metadata</h3>
      <p className="mt-2 text-[11px] leading-relaxed text-white/60">This replaces the entire personal music catalogue with a fresh index of every supported audio file under your music folder. Explo reads embedded tags again instead of reusing existing catalogue records. It does not edit audio files, embedded tags, folders, account settings or other users' catalogues.</p>
      <p className="mt-2 text-[11px] leading-relaxed text-red-200/80">This permanently discards catalogue-only information that cannot be reconstructed from audio tags: Explo playlists and playlist memberships, deleted-track history, MusicBrainz release verification decisions and manual catalogue relationships. Curated status is recalculated from the existing folder partition. A complete file traversal and at least one supported audio file are required. If any file fails to index, Explo restores the previous catalogue from its database backup.</p>
      {status && <p role="status" className="mt-3 text-[11px] text-white/70">Latest reindex: <span className="font-semibold">{status.status}</span>{status.totalFiles ? ` · ${status.processedFiles || 0}/${status.totalFiles} files` : ''}{status.error ? ` · ${status.error}` : ''}</p>}
      {error && <p role="alert" className="mt-2 text-[11px] text-red-200">{error}</p>}
      <button type="button" onClick={() => { setError(''); setConfirmation(''); setConfirmOpen(true) }} disabled={busy || (status && ['preparing', 'backing-up', 'rebuilding'].includes(status.status))} className="mt-3 rounded-lg border border-red-400/40 bg-red-950/40 px-3 py-2 text-xs font-semibold text-red-100 hover:bg-red-900/50 disabled:opacity-40">Reindex entire catalogue…</button>
      {confirmOpen && (
        <div className="fixed inset-0 z-[110] flex items-center justify-center bg-black/85 p-4">
          <section role="alertdialog" aria-modal="true" aria-labelledby="catalog-reindex-title" className="w-full max-w-lg rounded-xl border border-red-400/40 bg-[#151515] p-5 shadow-2xl">
            <h3 id="catalog-reindex-title" className="text-base font-semibold text-white">Replace the entire music catalogue?</h3>
            <p className="mt-2 text-xs leading-relaxed text-white/65">All catalogue records and catalogue-only data listed above will be discarded after a successful rebuild. Your music files and their embedded metadata are the source of truth. Do not start this while files are being moved or edited.</p>
            <label className="mt-4 block text-xs text-white/70">Type <strong className="text-red-200">REINDEX</strong> to enable the operation.
              <input autoComplete="off" value={confirmation} onChange={event => setConfirmation(event.target.value)} className="mt-2 w-full rounded-lg border border-white/15 bg-black/40 px-3 py-2 text-sm text-white" />
            </label>
            <div className="mt-5 flex justify-end gap-2">
              <button type="button" onClick={() => { setConfirmOpen(false); setConfirmation('') }} disabled={busy} className="rounded-lg border border-white/15 px-4 py-2 text-xs text-white/75">Cancel</button>
              <button type="button" onClick={start} disabled={busy || confirmation !== 'REINDEX'} className="rounded-lg border border-red-300/40 bg-red-700 px-4 py-2 text-xs font-semibold text-white disabled:opacity-40">{busy ? 'Starting…' : 'Rebuild catalogue'}</button>
            </div>
          </section>
        </div>
      )}
    </section>
  )
}

const NAVIDROME_TOML = `# Import Explo's custom Singles collection identifier.
[Tags.explo_single_collection_id]
Aliases = ["EXPLO_SINGLE_COLLECTION_ID"]
Album = true

# Prefer Explo's artist Singles collection ID.
# Otherwise, use MusicBrainz release ID.
# Finally, use normal album metadata.
[PID]
Album = "explo_single_collection_id|musicbrainz_albumid|albumartistid,album,albumversion,releasedate"
`

function GuidesSection() {
  const [copied, setCopied] = useState(false)
  const copyConfig = async () => {
    try {
      await navigator.clipboard.writeText(NAVIDROME_TOML)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="mt-6 space-y-5">
      <div>
        <SectionLabel>Guides</SectionLabel>
        <h2 className="mt-2 text-xl font-bold text-white">Guides and how-to</h2>
        <p className="mt-2 max-w-2xl text-[12px] leading-relaxed text-muted">Learn how Explo's workflows work, what needs to be configured elsewhere, and when each option makes sense. These guides explain both the steps and the trade-offs.</p>
      </div>

      <details open className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <summary className="cursor-pointer text-[14px] font-semibold text-white">Navidrome — verified Singles collections</summary>
        <div className="mt-4 space-y-4 text-[12px] leading-relaxed text-muted">
          <div>
            <h3 className="font-semibold text-white">What this configuration does</h3>
            <p className="mt-1">Explo writes a stable, artist-scoped collection identifier into verified Single tracks. This Navidrome configuration tells Navidrome to use that identifier when grouping albums. Verified tracks by the same primary artist can then appear together as one <strong className="text-white">Singles - Artist Name</strong> collection instead of many separate one-track albums.</p>
            <p className="mt-2">This controls how Navidrome groups metadata. Explo still has to verify the MusicBrainz release and apply the metadata to the audio file.</p>
          </div>
          <div>
            <h3 className="font-semibold text-white">1. Open Navidrome's configuration file</h3>
            <p className="mt-1">The file is <code className="text-white">navidrome.toml</code> in Navidrome's data directory. When the host data directory is mounted to <code className="text-white">/data</code> in Docker, the in-container path is <code className="text-white">/data/navidrome.toml</code>.</p>
            <p className="mt-2">For the ZimaOS layout documented here, edit <code className="text-white">/ZimaOS-HD/AppData/navidrome/data/navidrome.toml</code> on the host. If your data mount differs, use its host-side directory instead.</p>
          </div>
          <div>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="font-semibold text-white">2. Add this configuration</h3>
              <button type="button" onClick={copyConfig} className="rounded-full border border-ui-border px-3 py-1.5 text-[11px] font-semibold text-white hover:border-accent hover:text-accent">{copied ? 'Copied' : 'Copy configuration'}</button>
            </div>
            <pre className="mt-2 overflow-x-auto rounded-lg border border-ui-border bg-[#0b0b0b] p-3 text-[11px] leading-relaxed text-[#d6e5d6]"><code>{NAVIDROME_TOML}</code></pre>
            <p className="mt-2">If the file already has other settings, keep them and merge these sections into it. Do not overwrite unrelated configuration.</p>
          </div>
          <div>
            <h3 className="font-semibold text-white">3. Restart and scan</h3>
            <ol className="mt-1 list-decimal space-y-1 pl-5">
              <li>Save the file.</li><li>Restart the Navidrome container.</li><li>Trigger a full Navidrome library scan so the custom tag and grouping rule are applied.</li>
            </ol>
          </div>
          <div>
            <h3 className="font-semibold text-white">4. What to expect</h3>
            <p className="mt-1">After Explo verifies a MusicBrainz Single and applies its metadata, Navidrome should group it under <strong className="text-white">Singles - Primary Artist</strong>. The track keeps its full artist credit; the collection uses its primary artist.</p>
            <p className="mt-2">A scan immediately after adding this configuration may show no visible change if no tracks have the <code className="text-white">EXPLO_SINGLE_COLLECTION_ID</code> tag yet. Explo adds that tag when verified-Single metadata is applied.</p>
          </div>
          <div className="rounded-lg border border-amber-400/20 bg-amber-400/5 p-3 text-[11px] text-amber-100/90"><strong>Do not reindex Explo for this.</strong> A Navidrome full scan is separate from Explo's catalogue reindex. The Navidrome scan is what makes Navidrome reread the tags.</div>
        </div>
      </details>

      <details className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <summary className="cursor-pointer text-[14px] font-semibold text-white">Connecting external services and storage</summary>
        <div className="mt-4 space-y-3 text-[12px] leading-relaxed text-muted">
          <div><h3 className="font-semibold text-white">Media server connection</h3><p className="mt-1">Explo connects to Navidrome/Subsonic, Jellyfin, Emby, Plex or MPD to check which tracks are already available and to create or update playlists. The media server must already be installed, running and reachable from the Explo container. Enter the server URL as seen from the container's network, not automatically the address you use in your browser. For Docker deployments, <code className="text-white">localhost</code> inside Explo refers to the Explo container itself, not another container or your host.</p><p className="mt-1">Use an account with permission to read the relevant music library and manage playlists. Some server operations or multi-user setups may require the separate administrator credentials. If authentication fails, check the URL, credentials, server permissions and whether both containers can reach each other before changing unrelated settings.</p></div>
          <div><h3 className="font-semibold text-white">ListenBrainz account</h3><p className="mt-1">Create or use a ListenBrainz account, then enter your username and user token in Explo's Discovery settings. The token lets Explo retrieve recommendations associated with your account. Keep it private; saved credentials are write-only in Explo. ListenBrainz is a recommendation source, not a download provider.</p></div>
          <div><h3 className="font-semibold text-white">YouTube Music browser authentication</h3><p className="mt-1">If you select YouTube Music as the recommendation source, complete its browser authentication in the Explo setup wizard and save the resulting authentication for your account. This allows Explo to read your personalized home recommendations. It is separate from the optional YouTube Data API key and optional yt-dlp cookies used by the download provider. If the connection expires, reconnect it through the wizard rather than repeatedly starting runs that cannot retrieve recommendations.</p></div>
          <div><h3 className="font-semibold text-white">Docker volume mounts — why paths matter</h3><p className="mt-1">When a downloader such as Slskd or Lidarr saves files in another container, Explo cannot see those files just because both applications are running. Their host folders must be mounted into the Explo container at the paths configured for the integration. The two containers must refer to the same underlying files. A path that exists only inside Slskd or Lidarr is not automatically visible inside Explo.</p><p className="mt-1">For Explo's own managed music, use the music root configured by the deployment. New unreviewed downloads are organised under <code className="text-white">non-curated/Artist/Album</code>; curated music is kept separately. Do not point an external downloader at an unrelated directory and expect Explo to import it without the corresponding mount and integration settings.</p></div>
          <div className="rounded-lg border border-ui-border p-3"><strong className="text-white">Troubleshooting order:</strong> confirm the external app is running; confirm its URL is reachable from Explo; confirm the API key/account permissions; then confirm the shared volume mounts and in-container paths. This isolates connection problems from download/search problems.</div>
        </div>
      </details>

      <details className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <summary className="cursor-pointer text-[14px] font-semibold text-white">Download options — choose the right source</summary>
        <div className="mt-4 space-y-4 text-[12px] leading-relaxed text-muted">
          <p>Explo can try more than one download service. The enabled services are attempted in the order shown in Settings. A later provider can try a track when an earlier provider does not find or complete it. Tracks already present in your library are not downloaded again; they can still be included in the resulting playlist when the media server can find them.</p>
          <div>
            <h3 className="font-semibold text-white">YouTube / YouTube Music downloader</h3>
            <p className="mt-1">Explo searches for the requested track and downloads audio using yt-dlp. A YouTube Data API key is optional: without it, Explo uses its YouTube Music search integration. A cookies file can optionally be supplied to yt-dlp when a download needs an authenticated session.</p>
            <p className="mt-2"><strong className="text-white">Choose it when:</strong> you want the simplest setup and direct track-level downloads. It is the default provider and does not require you to host another download application.</p>
            <p className="mt-1"><strong className="text-white">Be aware:</strong> search results can be ambiguous, and YouTube can restrict or change access. Review matches and metadata rather than assuming every result is the exact recording. The optional YouTube Music discovery login is separate from the downloader's optional API key/cookies.</p>
          </div>
          <div>
            <h3 className="font-semibold text-white">Soulseek (Slskd)</h3>
            <p className="mt-1">Slskd is a separate application that connects to the Soulseek peer-to-peer music network. Explo sends searches to your Slskd instance, checks candidate files against your extension, bitrate, bit-depth and keyword filters, and monitors the download queue.</p>
            <p className="mt-2"><strong className="text-white">Before enabling it:</strong> install and run Slskd separately, create an API key in Slskd, enter its reachable URL and key in Explo, and make the Slskd download directory accessible to Explo through the deployment's volume mounts. The host path and the path visible inside the Explo container must refer to the same files.</p>
            <p className="mt-2"><strong className="text-white">Choose it when:</strong> you already use Soulseek and prefer to search for particular files or formats. <strong className="text-white">Be aware:</strong> results and availability depend on other peers; downloads can stall or fail, and file quality/metadata can vary. Keep filtering enabled and review files that matter to you.</p>
          </div>
          <div>
            <h3 className="font-semibold text-white">Lidarr</h3>
            <p className="mt-1">Lidarr is a separate music collection manager. Explo communicates with its API and asks it to search for the relevant album using MusicBrainz release-group information. Lidarr manages the search and download through the download clients configured in Lidarr; Explo monitors the request and imports the resulting file into its managed music area when the configured mounts allow it.</p>
            <p className="mt-2"><strong className="text-white">Before enabling it:</strong> install and configure Lidarr separately, set up its root folder, quality and metadata profiles and download clients, then enter its URL and API key in Explo. If downloads are to be moved between containers, configure the corresponding Lidarr-to-Explo volume mounts and paths.</p>
            <p className="mt-2"><strong className="text-white">Choose it when:</strong> you want Lidarr to manage album-oriented acquisition and already operate a Lidarr library. <strong className="text-white">Be aware:</strong> Lidarr is album-centric, not a lightweight one-track search. A request may add or monitor an album in Lidarr, so use it when that broader library-management behaviour is wanted.</p>
          </div>
          <div className="rounded-lg border border-ui-border p-3">
            <h3 className="font-semibold text-white">Provider order and setup advice</h3>
            <p className="mt-1">The order in <strong className="text-white">Settings → Download providers → Enabled download services</strong> is the fallback order. Only enable Slskd or Lidarr after their separate applications, credentials and shared paths are working. If you only want straightforward track downloads, leave YouTube enabled on its own. Adding providers does not improve discovery recommendations; discovery source and download source are separate settings.</p>
          </div>
        </div>
      </details>

      <details className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <summary className="cursor-pointer text-[14px] font-semibold text-white">Manual runs — test or run a playlist now</summary>
        <div className="mt-4 space-y-3 text-[12px] leading-relaxed text-muted">
          <p>A manual run starts the selected playlist immediately. It uses the same discovery, library matching, download-provider and playlist workflow as an automatic run, but you choose when it starts.</p>
          <div><h3 className="font-semibold text-white">How to run one</h3><ol className="mt-1 list-decimal space-y-1 pl-5"><li>Open the Explo page and choose a playlist, such as Daily Jams or Weekly Exploration.</li><li>Choose <strong className="text-white">Normal</strong> to download missing tracks, or <strong className="text-white">Skip</strong> to avoid downloads.</li><li>Press Run and follow the live Output panel. Use Stop if you need to stop the active run.</li></ol></div>
          <div><h3 className="font-semibold text-white">Normal mode</h3><p className="mt-1">Explo checks which requested tracks are already in your library and only attempts downloads for missing tracks. It then builds or updates the playlist using tracks the media server can find. This is the usual choice when you want to acquire new music.</p></div>
          <div><h3 className="font-semibold text-white">Skip mode</h3><p className="mt-1">No download providers are used. Explo creates the playlist from tracks already available in your library. Use this to test discovery, playlist matching or playlist creation without acquiring files.</p></div>
          <div><h3 className="font-semibold text-white">Playlist replacement</h3><p className="mt-1">The replacement option controls whether the generated playlist replaces the existing playlist or preserves its previous contents according to the playlist-sync behaviour. Turn replacement off when you want to retain prior entries; leave it on when you want the playlist to reflect the latest run. Check the resulting playlist if your media server has its own playlist permissions or matching rules.</p></div>
          <div className="rounded-lg border border-amber-400/20 bg-amber-400/5 p-3 text-[11px] text-amber-100/90"><strong>Good practice:</strong> use Skip mode first when testing a new discovery source or media-server connection. Use Normal mode once you are happy with the matches. Explo prevents a second run from starting while another run is active.</div>
        </div>
      </details>

      <details className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <summary className="cursor-pointer text-[14px] font-semibold text-white">Automatic runs — schedules and recurring playlists</summary>
        <div className="mt-4 space-y-3 text-[12px] leading-relaxed text-muted">
          <p>Automatic runs start a playlist on a schedule you configure in the Explo page. Each playlist has its own schedule, so you can enable only the playlists you want and choose their day and time.</p>
          <div><h3 className="font-semibold text-white">How to configure a schedule</h3><ol className="mt-1 list-decimal space-y-1 pl-5"><li>Find the playlist in the Explo page.</li><li>Enable its schedule and choose the day and time.</li><li>Save the schedule and confirm that the UI reports it as saved.</li><li>Use the manual Run action if you want to run it immediately rather than wait for the next scheduled time.</li></ol></div>
          <p>Scheduled runs use the configured discovery source and enabled download-provider order. They check the library before downloading, then sync the playlist. Keep the Explo container running at the scheduled time; a stopped container cannot execute its schedule.</p>
          <p><strong className="text-white">Choose automatic runs when</strong> you want new recommendations and playlist updates to happen regularly without remembering to start them. <strong className="text-white">Choose manual runs when</strong> you want control over timing, want to test settings, or want to run a one-off playlist.</p>
          <p><strong className="text-white">Avoid enabling every schedule at once</strong> until you know how much download activity you want. Multiple schedules can generate repeated work and more downloads. Start with one playlist and a convenient time, check its results, then add more.</p>
          <p className="text-[11px]">Schedules are stored by Explo. If a scheduled run is missed because the container was stopped, do not assume it will run retroactively; start a manual run if you still want that playlist updated.</p>
        </div>
      </details>

      <details className="rounded-xl border border-ui-border bg-surface/70 p-4">
        <summary className="cursor-pointer text-[14px] font-semibold text-white">Discovery sources — where recommendations come from</summary>
        <div className="mt-4 space-y-3 text-[12px] leading-relaxed text-muted">
          <div><h3 className="font-semibold text-white">ListenBrainz</h3><p className="mt-1">ListenBrainz uses your listening history and its recommendation playlists to suggest music. Configure your username and user token in Settings. It is a good default when you want recommendations based on listening history without connecting a browser session to YouTube Music.</p></div>
          <div><h3 className="font-semibold text-white">YouTube Music discovery</h3><p className="mt-1">This source retrieves recommendations from your YouTube Music home feed. It requires the separate browser authentication setup in the setup wizard; the downloader's YouTube API key does not replace this login. Use it when you prefer YouTube Music's personalized home recommendations. If authentication is missing or expires, discovery can fail until you reconnect it.</p></div>
          <p>Changing the discovery source does not change which download services are enabled. One setting decides <em>what music to look for</em>; the other decides <em>where Explo tries to obtain missing files</em>.</p>
        </div>
      </details>
    </div>
  )
}

function ConfigSection({ onWizard, tenantMode }) {
  const [settingsSection, setSettingsSection] = useState('settings')
  const [values, setValues] = useState({})
  const [original, setOriginal] = useState({})
  const [clearSecrets, setClearSecrets] = useState([])
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [saveStatus, setSaveStatus] = useState('')
  const [resetConfirmOpen, setResetConfirmOpen] = useState(false)
  const [resetting, setResetting] = useState(false)
  const [resetError, setResetError] = useState('')

  const loadSettings = useCallback(async () => {
    setLoading(true)
    try {
      const response = await fetchConfig()
      const loadedValues = response.values || {}
      const editableValues = { ...loadedValues }
      if (editableValues.EXPLO_SYSTEM === 'subsonic') {
        if (editableValues.SYSTEM_AUTH_METHOD === 'apikey') editableValues.SYSTEM_AUTH_METHOD = 'password'
        if (editableValues.ADMIN_SYSTEM_AUTH_METHOD === 'apikey') editableValues.ADMIN_SYSTEM_AUTH_METHOD = 'password'
      }
      setValues(editableValues)
      setOriginal(loadedValues)
    } catch (error) {
      setSaveStatus('Could not load settings: ' + (error.message || 'unknown error'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { loadSettings() }, [loadSettings])

  const changeValue = (key, value) => {
    setValues(current => {
      if (key === 'EXPLO_SYSTEM' && value === 'subsonic') {
        return { ...current, EXPLO_SYSTEM: value, SYSTEM_AUTH_METHOD: 'password', ADMIN_SYSTEM_AUTH_METHOD: 'password' }
      }
      return { ...current, [key]: value }
    })
    setClearSecrets(current => current.filter(item => item !== key))
  }

  const clearSecret = key => {
    setValues(current => ({ ...current, [key]: '' }))
    setClearSecrets(current => current.includes(key) ? current : [...current, key])
  }

  const handleSave = async () => {
    const updates = {}
    for (const group of SETTINGS_GROUPS) {
      for (const field of group.fields) {
        const value = String(values[field.key] ?? field.defaultValue ?? '')
        const previous = String(original[field.key] ?? field.defaultValue ?? '')
        if (field.secret) {
          if (value.trim() !== '') updates[field.key] = value
        } else if (value !== previous || (field.key === 'EXPLO_SYSTEM' && !original[field.key])) {
          updates[field.key] = value
        }
      }
    }
    if (Object.keys(updates).length === 0 && clearSecrets.length === 0) {
      setSaveStatus('No changes to save.')
      return
    }
    setSaving(true)
    setSaveStatus('Saving…')
    try {
      await saveConfigValues(updates, clearSecrets)
      addActivity('Personal settings updated.')
      await loadSettings()
      setClearSecrets([])
      setSaveStatus('Saved. Changes apply to the next run.')
    } catch (error) {
      addActivity('Settings save failed: ' + error.message, 'ERROR')
      setSaveStatus('Could not save settings: ' + (error.message || 'unknown error'))
    } finally {
      setSaving(false)
    }
  }

  const handleReset = async () => {
    if (resetting) return
    setResetting(true)
    setResetError('')
    try {
      await resetConfig()
      setResetConfirmOpen(false)
      addActivity('Personal settings reset requested.')
      const poll = async () => {
        try { await fetch('/api/ui/config'); location.reload() }
        catch { setTimeout(poll, 1500) }
      }
      setTimeout(poll, 1500)
    } catch (error) {
      addActivity('Settings reset failed: ' + error.message, 'ERROR')
      setResetError('Reset failed: ' + (error.message || 'unknown error'))
    } finally {
      setResetting(false)
    }
  }

  return (
    <div>
      <nav aria-label="Settings sections" className="mb-5 flex items-center gap-5 border-b border-ui-border">
        <button type="button" onClick={() => setSettingsSection('settings')} aria-current={settingsSection === 'settings' ? 'page' : undefined} className={`border-b-2 pb-2 text-[13px] transition-colors ${settingsSection === 'settings' ? 'border-accent text-white' : 'border-transparent text-muted hover:text-white'}`}>Settings</button>
        <button type="button" onClick={() => setSettingsSection('guides')} aria-current={settingsSection === 'guides' ? 'page' : undefined} className={`border-b-2 pb-2 text-[13px] transition-colors ${settingsSection === 'guides' ? 'border-accent text-white' : 'border-transparent text-muted hover:text-white'}`}>Guides</button>
      </nav>
      {settingsSection === 'guides' ? <GuidesSection /> : <>
      <DiscoveryProviderSection />
      <div className="mt-6">
        <div className="flex items-center justify-between gap-3 mb-2">
          <SectionLabel>Personal settings</SectionLabel>
          <button type="button" onClick={handleSave} disabled={loading || saving} className="rounded-full bg-accent px-4 py-2 text-[11px] font-semibold text-black disabled:opacity-40">
            {saving ? 'Saving…' : 'Save changes'}
          </button>
        </div>
        <p className="mb-4 text-[11px] text-muted">Change your personal integrations and download behaviour here. Saved credentials are write-only. Music storage locations are managed automatically by your administrator.</p>
        {saveStatus && <p role="status" className="mb-3 text-[11px] text-muted">{saveStatus}</p>}
        {loading ? <p className="text-[12px] text-muted">Loading settings…</p> : (
          <div className="space-y-3">
            {SETTINGS_GROUPS.map((group, index) => (
              <details key={group.title} open={index === 0} className="rounded-[8px] border border-ui-border bg-surface/70 p-3.5">
                <summary className="cursor-pointer text-[13px] font-semibold text-white">{group.title}</summary>
                <p className="mb-3 mt-2 text-[11px] text-muted">{group.description}</p>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  {group.fields.map(field => (
                    <SettingsField
                      key={field.key}
                      field={field}
                      system={values.EXPLO_SYSTEM}
                      value={values[field.key]}
                      configured={values[field.key + '_CONFIGURED'] === 'true' || (field.key === 'LISTENBRAINZ_USER_TOKEN' && values.LISTENBRAINZ_TOKEN_CONFIGURED === 'true')}
                      clearRequested={clearSecrets.includes(field.key)}
                      onChange={changeValue}
                      onClear={clearSecret}
                    />
                  ))}
                </div>
              </details>
            ))}
          </div>
        )}
      </div>

      <DownloadPathSection />\n\n      <CatalogReindexSection enabled={!!tenantMode} />

      <div className="mt-6">
        <SectionLabel>Setup</SectionLabel>
        <div className="flex flex-col items-start gap-2.5">
          <button
            onClick={onWizard}
            className="bg-transparent border-none text-muted text-[13px] cursor-pointer p-0 hover:text-white transition-colors"
          >
            Re-run setup wizard →
          </button>
          <button
            onClick={() => { setResetError(''); setResetConfirmOpen(true) }}
            className="bg-transparent border-none text-[#c0392b] text-[13px] cursor-pointer p-0 hover:text-[#d65546] transition-colors"
          >
            Reset all settings
          </button>
        </div>
      </div>

      {resetConfirmOpen && (
        <div className="fixed inset-0 z-[100] flex items-center justify-center bg-black/80 p-4" onMouseDown={event => { if (event.target === event.currentTarget && !resetting) setResetConfirmOpen(false) }}>
          <section role="alertdialog" aria-modal="true" aria-labelledby="reset-settings-title" aria-describedby="reset-settings-description" className="w-full max-w-md rounded-xl border border-red-300/25 bg-[#151817] p-5 shadow-2xl">
            <h3 id="reset-settings-title" className="text-base font-semibold text-white">Reset all personal settings?</h3>
            <p id="reset-settings-description" className="mt-2 text-sm text-white/60">This clears your personal configuration and returns you to the setup wizard. Your administrator-managed music storage and other users' settings are not changed.</p>
            {resetError && <p role="alert" className="mt-3 rounded-lg border border-red-300/25 bg-red-300/10 px-3 py-2 text-xs text-red-100">{resetError}</p>}
            <div className="mt-5 flex justify-end gap-2">
              <button type="button" onClick={() => setResetConfirmOpen(false)} disabled={resetting} className="rounded-lg border border-white/15 px-4 py-2 text-sm text-white/75 hover:bg-white/10 disabled:opacity-40">Cancel</button>
              <button type="button" onClick={handleReset} disabled={resetting} className="rounded-lg border border-red-300/40 bg-red-500/80 px-4 py-2 text-sm font-semibold text-white hover:bg-red-500 disabled:cursor-wait disabled:opacity-50">{resetting ? 'Resetting…' : 'Reset settings'}</button>
            </div>
          </section>
        </div>
      )}
      </>}
    </div>
  )
}

// ── Logs Tab ──────────────────────────────────────────────────────────────────
// Displays the full server log file. Fetches its own log data from the API.

function LogsSection() {
  const [logFileEntries, setLogFileEntries] = useState([])
  const panelRef = useRef(null)

  const loadLog = () => {
    fetchLogs().then(text => {
      setLogFileEntries(text.split('\n').filter(l => l.trim()).map(l => ({ raw: l, ...parseSlogLine(l) })))
    })
  }

  useEffect(() => { loadLog() }, [])

  useEffect(() => {
    if (panelRef.current) panelRef.current.scrollTop = panelRef.current.scrollHeight
  }, [logFileEntries])

  return (
    <div className="mt-6">
      <div className="flex items-center justify-between mb-3.5">
        <SectionLabel className="">Log</SectionLabel>
        <button
          onClick={loadLog}
          className="bg-transparent border-none text-muted text-[11px] cursor-pointer p-0 hover:text-white transition-colors"
        >
          Refresh
        </button>
      </div>

      {logFileEntries.length === 0 ? (
        <p className="text-[12px] text-muted py-1">No log output yet.</p>
      ) : (
        <Panel ref={panelRef} className="h-[400px]">
          {logFileEntries.map((e, i) => <LogRow key={i} entry={e} />)}
        </Panel>
      )}
    </div>
  )
}

function RepairPage({ enabled = true }) {
  const [section, setSection] = useState('metadata')
  return <div className="space-y-4 text-white">
    <nav aria-label="Repair sections" className="flex items-center gap-5 border-b border-[#292929]">
      <button type="button" onClick={() => setSection('metadata')} aria-current={section === 'metadata' ? 'page' : undefined}
        className={'border-b-2 pb-3 text-[20px] font-bold transition-colors ' + (section === 'metadata' ? 'border-accent text-white' : 'border-transparent text-[#777] hover:text-white')}>Metadata Repair</button>
      <button type="button" onClick={() => setSection('albums')} aria-current={section === 'albums' ? 'page' : undefined}
        className={'border-b-2 pb-3 text-[20px] font-bold transition-colors ' + (section === 'albums' ? 'border-accent text-white' : 'border-transparent text-[#777] hover:text-white')}>Album Repair</button>
    </nav>
    {section === 'metadata'
      ? <FindTracksErrorBoundary key="metadata-repair"><MusicSearch initialPage="repair" /></FindTracksErrorBoundary>
      : enabled
        ? <AlbumRepair />
        : <p className="rounded-lg border border-white/10 p-4 text-sm text-white/50">Album Repair requires an authenticated personal workspace.</p>}
  </div>
}

// ── Settings ──────────────────────────────────────────────────────────────────
// Tab shell. Routes between Home, Settings, and Logs sections.

export default function Settings({ authDisabled, tenantMode, isAdmin, onWizard, onLogout }) {
  const [activeTab, setActiveTab] = useState('music-management')
  const [bgCover, setBgCover] = useState(null)

  useEffect(() => {
    Promise.all(['weekly-exploration', 'weekly-jams', 'daily-jams', 'on-repeat', 'fresh-releases'].map(
      t => fetchPlaylistTracks(t).catch(() => ({ tracks: [] }))
    )).then(results => {
      const covers = results.flatMap(r => (r.tracks ?? []).map(t => t.coverUrl).filter(Boolean))
      if (covers.length) {
        setBgCover(covers[Math.floor(Math.random() * covers.length)])
      }
    })
  }, [])

  return (
    <div style={{ position: 'relative', minHeight: '100vh' }}>
      <UpdateNotification />
      {/* Page background art */}
      <div style={{ position: 'fixed', inset: 0, zIndex: 0, background: '#121212', overflow: 'hidden', willChange: 'transform' }}>
        <AnimatePresence>
          {bgCover && (
            <motion.img
              key={bgCover}
              src={bgCover}
              alt=""
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 2, ease: 'easeInOut' }}
              style={{
                position: 'absolute', inset: 0,
                width: '100%', height: '100%',
                objectFit: 'cover',
                filter: 'blur(90px) saturate(1.8) brightness(0.14)',
                transform: 'scale(1.15) translateZ(0)',
                willChange: 'opacity',
              }}
            />
          )}
        </AnimatePresence>
      </div>

      {/* Content */}
      <div style={{ position: 'relative', zIndex: 1 }} className="min-h-screen">
        <div className="max-w-[980px] mx-auto px-6 pb-12">
          <header className="flex items-baseline gap-4 pt-5 pb-0 border-b border-ui-border mb-6">
            <span className="text-[16px] leading-none font-bold tracking-tight text-accent">Explo</span>
            <nav className="flex gap-0.5 items-baseline flex-1">
              <button className={tabBtnCls(activeTab === 'music-management')} onClick={() => setActiveTab('music-management')}>Music Management</button>
              <button className={tabBtnCls(activeTab === 'run')} onClick={() => setActiveTab('run')}>Explo</button>
              <button className={tabBtnCls(activeTab === 'search')} onClick={() => setActiveTab('search')}>Find Tracks</button>
              <button className={tabBtnCls(activeTab === 'repair')} onClick={() => setActiveTab('repair')}>Repair</button>
              <button className={tabBtnCls(activeTab === 'config')} onClick={() => setActiveTab('config')}>Settings</button>
              <button className={tabBtnCls(activeTab === 'logs')} onClick={() => setActiveTab('logs')}>Logs</button>
              {isAdmin && <button className={tabBtnCls(activeTab === 'admin')} onClick={() => setActiveTab('admin')}>Users</button>}
            </nav>
            {authDisabled ? (
              <span
                title="UI_USERNAME and UI_PASSWORD are not set, so the web UI is open to anyone who can reach it."
                className="pb-2 text-[12px] text-muted/70 cursor-default select-none"
              >
                Auth disabled
              </span>
            ) : (
              <button
                onClick={onLogout}
                className="pb-2 text-[12px] text-muted hover:text-white transition-colors cursor-pointer bg-transparent border-none"
              >
                Sign out
              </button>
            )}
          </header>

          {activeTab === 'music-management' && <MusicManagement enabled={!!tenantMode} />}
          {activeTab === 'run' && <HomeSection />}
          {activeTab === 'search' && <FindTracksErrorBoundary key={activeTab}><MusicSearch initialPage="find" /></FindTracksErrorBoundary>}
          {activeTab === 'repair' && <RepairPage enabled={!!tenantMode} />}
          {activeTab === 'config' && <ConfigSection onWizard={onWizard} tenantMode={tenantMode} />}
          {activeTab === 'logs' && <LogsSection />}
          {activeTab === 'admin' && isAdmin && <AdminUsers />}
        </div>
      </div>
    </div>
  )
}
