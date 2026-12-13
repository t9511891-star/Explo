import { useEffect, useMemo, useState } from 'react'
import { downloadSearchedTracks, searchMusicTracks } from '../lib/api'

function durationLabel(milliseconds) {
  const seconds = Math.floor((Number(milliseconds) || 0) / 1000)
  if (!seconds) return ''
  return String(Math.floor(seconds / 60)) + ':' + String(seconds % 60).padStart(2, '0')
}

function fieldMatches(line, key, value) {
  return line.includes(key + '="' + value + '"') || line.includes(key + '=' + value)
}

export default function MusicSearch({ onBack }) {
  const [mode, setMode] = useState('single')
  const [singleQuery, setSingleQuery] = useState('')
  const [multipleQueries, setMultipleQueries] = useState('')
  const [results, setResults] = useState([])
  const [selected, setSelected] = useState({})
  const [loading, setLoading] = useState(false)
  const [downloading, setDownloading] = useState(false)
  const [activeTracks, setActiveTracks] = useState([])
  const [progress, setProgress] = useState({})
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')

  const selectedTracks = useMemo(() => results.flatMap(result => {
    const videoId = selected[result.query]
    const track = (result.tracks || []).find(item => item.videoId === videoId)
    return track ? [track] : []
  }), [results, selected])

  function changeMode(nextMode) {
    setMode(nextMode)
    setResults([])
    setSelected({})
    setError('')
    setMessage('')
  }

  async function handleSearch(event) {
    event.preventDefault()
    const queries = mode === 'single'
      ? [singleQuery.trim()]
      : multipleQueries.split(/\r?\n/).map(value => value.trim()).filter(Boolean)
    if (!queries.length || queries.some(value => !value)) {
      setError('Enter at least one track to search for.')
      return
    }
    setLoading(true)
    setError('')
    setMessage('')
    setResults([])
    setSelected({})
    try {
      const response = await searchMusicTracks(queries)
      setResults(response.results || [])
      const hasMatches = (response.results || []).some(item => item.tracks && item.tracks.length)
      const hasErrors = (response.results || []).some(item => item.error)
      if (!hasMatches && !hasErrors) {
        setMessage('No song matches were found. Try a more specific title or include the artist.')
      }
    } catch (err) {
      setError(err.message || 'Search failed. Please try again.')
    } finally {
      setLoading(false)
    }
  }

  async function handleDownload() {
    if (!selectedTracks.length || downloading) return
    setError('')
    setMessage('')
    setActiveTracks(selectedTracks)
    setProgress(Object.fromEntries(selectedTracks.map(track => [track.videoId, 'Queued'])))
    try {
      const response = await downloadSearchedTracks(selectedTracks)
      setDownloading(true)
      setMessage('Queued ' + response.selected + ' track(s) for download.' +
        (response.duplicates_removed ? ' Removed ' + response.duplicates_removed + ' duplicate selection(s).' : ''))
    } catch (err) {
      setProgress({})
      setError(err.message || 'Could not start the download.')
    }
  }

  useEffect(() => {
    if (!downloading) return undefined
    const controller = new AbortController()

    async function followRun() {
      try {
        const response = await fetch('/api/ui/run/events', {
          credentials: 'include',
          signal: controller.signal,
        })
        if (!response.ok || !response.body) throw new Error('Could not follow download progress.')
        const reader = response.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ''
        while (true) {
          const { done, value } = await reader.read()
          if (done) break
          buffer += decoder.decode(value, { stream: true })
          const blocks = buffer.split('\n\n')
          buffer = blocks.pop() || ''
          for (const block of blocks) {
            let eventType = ''
            let data = ''
            for (const line of block.split('\n')) {
              if (line.startsWith('event: ')) eventType = line.slice(7).trim()
              if (line.startsWith('data: ')) data = line.slice(6)
            }
            if (eventType === 'done') {
              const exitCode = Number.parseInt(data, 10)
              setProgress(current => {
                const next = { ...current }
                for (const track of activeTracks) {
                  if (next[track.videoId] === 'Queued' || next[track.videoId] === 'Downloading') {
                    next[track.videoId] = 'Check output'
                  }
                }
                return next
              })
              setMessage(exitCode === 0
                ? 'Download run finished. Review each track status below and check Home → Output for details.'
                : 'The download run encountered an error. Check Home → Output for details.')
              setDownloading(false)
              return
            }
            if (!data) continue
            setProgress(current => {
              const next = { ...current }
              for (const track of activeTracks) {
                const hasVideoID = data.includes('video_id=')
                const matchesTrack = hasVideoID
                  ? fieldMatches(data, 'video_id', track.videoId)
                  : fieldMatches(data, 'title', track.title) && fieldMatches(data, 'artist', track.artist)
                if (!matchesTrack) continue
                if (data.includes('enriching YouTube Music track metadata')) next[track.videoId] = 'Enriching metadata'
                else if (data.includes('track download started')) next[track.videoId] = 'Downloading'
                else if (data.includes('track download completed')) next[track.videoId] = 'Downloaded'
                else if (data.includes('track download skipped')) next[track.videoId] = 'Already in library'
                else if (data.includes('track download failed')) next[track.videoId] = 'Failed'
              }
              return next
            })
          }
        }
        if (!controller.signal.aborted) {
          setDownloading(false)
          setMessage('Download progress stream ended. Check Home → Output for the final result.')
        }
      } catch (err) {
        if (err.name !== 'AbortError') {
          setDownloading(false)
          setError(err.message || 'Lost the download progress stream. The download may still have completed; check Home → Output.')
        }
      }
    }

    followRun()
    return () => controller.abort()
  }, [downloading, activeTracks])

  return (
    <div className="min-h-screen bg-[#101010] text-white px-5 py-6">
      <div className="max-w-[980px] mx-auto">
        <div className="flex items-center justify-between gap-4 mb-8">
          <div>
            <div className="text-[11px] uppercase tracking-[3px] text-[#888]">Explo · music acquisition</div>
            <h1 className="text-[28px] font-bold mt-2">Search music<span className="text-accent">.</span></h1>
            <p className="text-[13px] text-[#999] mt-2">Find the right recording before adding it to your library.</p>
          </div>
          <button type="button" onClick={onBack} className="border border-[#333] rounded-full px-4 py-2 text-[12px] text-[#bbb] hover:text-white">Back</button>
        </div>

        <div className="flex gap-2 mb-4">
          <button type="button" onClick={() => changeMode('single')} className={"rounded-full px-4 py-2 text-[12px] " + (mode === 'single' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Single track</button>
          <button type="button" onClick={() => changeMode('multiple')} className={"rounded-full px-4 py-2 text-[12px] " + (mode === 'multiple' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Multiple tracks</button>
        </div>

        <form onSubmit={handleSearch} className="rounded-xl border border-[#292929] bg-[#171717] p-4">
          {mode === 'single' ? (
            <label className="block text-[12px] text-[#aaa]">
              Track title and artist
              <input value={singleQuery} onChange={event => setSingleQuery(event.target.value)} maxLength={200}
                placeholder="e.g. Radiohead - Weird Fishes / Arpeggi"
                className="mt-2 w-full bg-[#101010] border border-[#333] rounded-lg px-3 py-3 text-[14px] text-white outline-none focus:border-accent" />
            </label>
          ) : (
            <label className="block text-[12px] text-[#aaa]">
              One track per line (up to 25)
              <textarea value={multipleQueries} onChange={event => setMultipleQueries(event.target.value)} rows={7}
                placeholder={'Radiohead - Weird Fishes / Arpeggi\nBjörk - Jóga\nMassive Attack - Teardrop'}
                className="mt-2 w-full bg-[#101010] border border-[#333] rounded-lg px-3 py-3 text-[14px] text-white outline-none focus:border-accent resize-y" />
            </label>
          )}
          <div className="flex items-center justify-between gap-3 mt-4">
            <p className="text-[11px] text-[#777]">Search results are suggestions. Select the correct recording before downloading.</p>
            <button type="submit" disabled={loading} className="shrink-0 rounded-full bg-accent text-black font-semibold text-[12px] px-5 py-2.5 disabled:opacity-40">
              {loading ? 'Searching…' : 'Search YouTube Music'}
            </button>
          </div>
        </form>

        {error && <p role="alert" className="mt-4 text-[12px] text-[#ef8585]">{error}</p>}
        {message && <p role="status" className="mt-4 text-[12px] text-[#b8c99e]">{message}</p>}

        {results.length > 0 && (
          <div className="mt-6 flex items-center justify-between gap-4">
            <div className="text-[13px] font-semibold">Review matches <span className="text-[#777] font-normal">· {selectedTracks.length} selected</span></div>
            <button type="button" onClick={handleDownload} disabled={!selectedTracks.length || downloading}
              className="rounded-full bg-accent text-black font-semibold text-[12px] px-5 py-2.5 disabled:opacity-40">
              {downloading ? 'Downloading…' : 'Download selected (' + selectedTracks.length + ')'}
            </button>
          </div>
        )}

        <div className="mt-4 space-y-4">
          {results.map(result => (
            <section key={result.query} className="rounded-xl border border-[#292929] bg-[#171717] p-4">
              <div className="flex items-start justify-between gap-3 mb-3">
                <div>
                  <div className="text-[10px] uppercase tracking-[2px] text-[#777]">Search query</div>
                  <h2 className="text-[14px] font-semibold mt-1">{result.query}</h2>
                </div>
                {selected[result.query] && <button type="button" onClick={() => setSelected(current => ({ ...current, [result.query]: '' }))} className="text-[11px] text-[#999] hover:text-white">Clear selection</button>}
              </div>
              {result.error && <p className="text-[12px] text-[#ef8585]">{result.error}</p>}
              {!result.error && (!result.tracks || result.tracks.length === 0) && <p className="text-[12px] text-[#777]">No song matches found.</p>}
              <div className="space-y-2">
                {(result.tracks || []).map(track => {
                  const chosen = selected[result.query] === track.videoId
                  const state = progress[track.videoId]
                  return (
                    <div key={track.videoId} className={"flex items-center gap-3 rounded-lg border p-2.5 " + (chosen ? 'border-accent/70 bg-accent/5' : 'border-[#2a2a2a]')}>
                      <input type="radio" name={'match-' + result.query} checked={!!chosen}
                        onChange={() => setSelected(current => ({ ...current, [result.query]: track.videoId }))}
                        aria-label={'Select ' + track.title + ' by ' + track.artist} className="accent-[#1ed760]" />
                      <div className="w-12 h-12 shrink-0 rounded overflow-hidden bg-[#222]">
                        {track.coverUrl ? <img src={track.coverUrl} alt="" loading="lazy" className="w-full h-full object-cover" /> : <div className="w-full h-full flex items-center justify-center text-[#777]">♪</div>}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="text-[13px] font-medium truncate">{track.title}</div>
                        <div className="text-[11px] text-[#999] truncate mt-0.5">{track.artist}{track.album ? ' · ' + track.album : ''}{durationLabel(track.durationMs) ? ' · ' + durationLabel(track.durationMs) : ''}</div>
                      </div>
                      {state && <span className="text-[10px] text-[#b8c99e] shrink-0">{state}</span>}
                      <a href={'https://music.youtube.com/watch?v=' + encodeURIComponent(track.videoId)} target="_blank" rel="noreferrer"
                        className="text-[11px] text-[#aaa] hover:text-white shrink-0">YouTube Music ↗</a>
                    </div>
                  )
                })}
              </div>
            </section>
          ))}
        </div>
      </div>
    </div>
  )
}
