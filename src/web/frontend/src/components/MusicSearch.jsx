import { useEffect, useMemo, useRef, useState } from 'react'
import { downloadSearchedTracks, searchMusicTracks } from '../lib/api'

function durationLabel(milliseconds) {
  const seconds = Math.floor((Number(milliseconds) || 0) / 1000)
  if (!seconds) return ''
  return String(Math.floor(seconds / 60)) + ':' + String(seconds % 60).padStart(2, '0')
}

function fieldMatches(line, key, value) {
  return line.includes(key + '="' + value + '"') || line.includes(key + '=' + value)
}

function trackLabel(track) {
  if (!track) return 'No match available'
  return track.title + ' — ' + track.artist + (track.album ? ' · ' + track.album : '')
}

export default function MusicSearch() {
  const [mode, setMode] = useState('single')
  const [singleQuery, setSingleQuery] = useState('')
  const [multipleQueries, setMultipleQueries] = useState('')
  const [resultsByMode, setResultsByMode] = useState({ single: [], multiple: [] })
  const [selectedTracksByMode, setSelectedTracksByMode] = useState({ single: {}, multiple: {} })
  const [collapsedByMode, setCollapsedByMode] = useState({ single: {}, multiple: {} })
  const results = resultsByMode[mode] || []
  const selectedTracksById = selectedTracksByMode[mode] || {}
  const collapsed = collapsedByMode[mode] || {}
  const [loading, setLoading] = useState(false)
  const [downloading, setDownloading] = useState(false)
  const [activeTracks, setActiveTracks] = useState([])
  const [progress, setProgress] = useState({})
  const [outputLines, setOutputLines] = useState([])
  const [outputExpanded, setOutputExpanded] = useState(false)
  const outputRef = useRef(null)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [potentialMatches, setPotentialMatches] = useState([])

  const selectedTracks = useMemo(
    () => Object.values(selectedTracksById),
    [selectedTracksById]
  )

  function selectTrack(_query, track) {
    setPotentialMatches([])
    setMessage('')
    setSelectedTracksByMode(current => {
      const nextForMode = { ...(current[mode] || {}) }
      if (nextForMode[track.videoId]) {
        delete nextForMode[track.videoId]
      } else {
        nextForMode[track.videoId] = track
      }
      return { ...current, [mode]: nextForMode }
    })
  }

  function clearSelection(query) {
    setPotentialMatches([])
    setMessage('')
    const result = results.find(item => item.query === query)
    if (!result) return
    setSelectedTracksByMode(current => {
      const nextForMode = { ...(current[mode] || {}) }
      for (const track of result.tracks || []) delete nextForMode[track.videoId]
      return { ...current, [mode]: nextForMode }
    })
  }

  function removeSelectedTrack(videoId) {
    setPotentialMatches([])
    setMessage('')
    setSelectedTracksByMode(current => {
      const nextForMode = { ...(current[mode] || {}) }
      delete nextForMode[videoId]
      return { ...current, [mode]: nextForMode }
    })
  }

  function changeMode(nextMode) {
    setMode(nextMode)
    setPotentialMatches([])
    setError('')
    setMessage('')
    // Results and selected tracks intentionally survive mode changes.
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
    setOutputLines(current => [...current, 'Searching YouTube Music: ' + queries.join(' · ')].slice(-500))
    try {
      const response = await searchMusicTracks(queries)
      const incoming = response.results || []
      setResultsByMode(current => {
        const next = [...(current[mode] || [])]
        for (const item of incoming) {
          const index = next.findIndex(existing => existing.query === item.query)
          if (index >= 0) next[index] = item
          else next.push(item)
        }
        return { ...current, [mode]: next }
      })
      setCollapsedByMode(current => {
        const next = { ...(current[mode] || {}) }
        for (const item of incoming) next[item.query] = false
        return { ...current, [mode]: next }
      })
      const hasMatches = incoming.some(item => item.tracks && item.tracks.length)
      const hasErrors = incoming.some(item => item.error)
      if (!hasMatches && !hasErrors) {
        setMessage('No song matches were found. Try a more specific title or include the artist.')
      } else {
        setMessage('Search results added. Your previous selections have been kept.')
      }
      for (const item of incoming) {
        if (item.error) setOutputLines(current => [...current, 'Search failed for "' + item.query + '": ' + item.error].slice(-500))
        else setOutputLines(current => [...current, 'Search completed for "' + item.query + '": ' + (item.tracks || []).length + ' matches.'].slice(-500))
      }
    } catch (err) {
      setError(err.message || 'Search failed. Please try again.')
      setOutputLines(current => [...current, 'Search failed: ' + (err.message || 'unknown error')].slice(-500))
    } finally {
      setLoading(false)
    }
  }

  function selectFirstMatches() {
    const additions = {}
    for (const result of results) {
      if (result.tracks && result.tracks.length) {
        const first = result.tracks[0]
        additions[first.videoId] = first
      }
    }
    if (!Object.keys(additions).length) return
    setPotentialMatches([])
    setMessage('')
    setSelectedTracksByMode(current => ({
      ...current,
      multiple: { ...(current.multiple || {}), ...additions },
    }))
    setMessage('Selected the first match for each search with results.')
  }

  async function handleDownload(confirmPotentialMatches = false) {
    if (!selectedTracks.length || downloading) return
    if (selectedTracks.length > 100) {
      setError('Select no more than 100 tracks for one download batch.')
      return
    }
    if (!confirmPotentialMatches) setPotentialMatches([])
    setError('')
    setMessage('')
    try {
      const response = await downloadSearchedTracks(selectedTracks, confirmPotentialMatches)
      setPotentialMatches([])
      setActiveTracks(selectedTracks)
      setProgress(Object.fromEntries(selectedTracks.map(track => [track.videoId, 'Queued'])))
      setOutputLines(current => [...current, 'Queueing ' + selectedTracks.length + ' selected track(s) for download.'].slice(-500))
      setDownloading(true)
      setMessage('Queued ' + response.selected + ' track(s) for download.' +
        (response.duplicates_removed ? ' Removed ' + response.duplicates_removed + ' duplicate selection(s).' : ''))
    } catch (err) {
      setProgress({})
      if (!confirmPotentialMatches && Array.isArray(err.potentialMatches) && err.potentialMatches.length) {
        setPotentialMatches(err.potentialMatches)
        setMessage('Review the possible library matches below. Nothing has been downloaded yet.')
        return
      }
      setError(err.message || 'Could not start the download.')
      setOutputLines(current => [...current, 'Could not start download: ' + (err.message || 'unknown error')].slice(-500))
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
            if (data) setOutputLines(current => [...current, data].slice(-500))
            if (eventType === 'done') {
              const exitCode = Number.parseInt(data, 10)
              setProgress(current => {
                const next = { ...current }
                for (const track of activeTracks) {
                  if (next[track.videoId] === 'Queued' || next[track.videoId] === 'Downloading' || next[track.videoId] === 'Enriching metadata') {
                    next[track.videoId] = 'Check output'
                  }
                }
                return next
              })
              setMessage(exitCode === 0
                ? 'Download run finished. Review each track status in the results below.'
                : 'The download run encountered an error. Review the search output below.')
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
          setMessage('Download progress stream ended. Review the search output for the final result.')
        }
      } catch (err) {
        if (err.name !== 'AbortError') {
          setDownloading(false)
          setError(err.message || 'Lost the download progress stream. The download may still have completed; review the search output.')
          setOutputLines(current => [...current, 'Download progress stream error: ' + (err.message || 'unknown error')].slice(-500))
        }
      }
    }

    followRun()
    return () => controller.abort()
  }, [downloading, activeTracks])

  useEffect(() => {
    if (outputRef.current) outputRef.current.scrollTop = outputRef.current.scrollHeight
  }, [outputLines, outputExpanded])

  function renderTrack(track, query, chosen) {
    const state = progress[track.videoId]
    return (
      <div key={track.videoId} className={'flex items-center gap-3 rounded-lg border p-2.5 ' + (chosen ? 'border-accent/70 bg-accent/5' : 'border-[#2a2a2a]')}>
        <input type="checkbox" checked={!!chosen}
          onChange={() => selectTrack(query, track)}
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
  }

  return (
    <div className="text-white">
      <div className="max-w-[980px] mx-auto">
      <div className="mb-6">
        <div className="text-[11px] uppercase tracking-[3px] text-[#888]">Explo · music acquisition</div>
        <h1 className="text-[28px] font-bold mt-2">Find Tracks<span className="text-accent">.</span></h1>
        <p className="text-[13px] text-[#999] mt-2">Find the right recording before adding it to your library.</p>
        <p className="text-[11px] text-[#777] mt-1">Similar-track warnings use your indexed library. Run a scan in Music Management before downloading if you have not scanned it yet.</p>
      </div>

        <div className="flex gap-2 mb-4">
          <button type="button" onClick={() => changeMode('single')} className={'rounded-full px-4 py-2 text-[12px] ' + (mode === 'single' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Single track</button>
          <button type="button" onClick={() => changeMode('multiple')} className={'rounded-full px-4 py-2 text-[12px] ' + (mode === 'multiple' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Multiple tracks</button>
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

        <section className="mt-4 rounded-xl border border-[#292929] bg-[#171717] p-3">
          <div className="flex items-center justify-between gap-3">
            <div className="min-w-0 flex-1">
              <div className="text-[10px] uppercase tracking-[2px] text-[#777]">Search and download output</div>
              <div className="mt-1 h-5 overflow-hidden text-ellipsis whitespace-nowrap text-[11px] text-[#aaa]" title={outputLines[outputLines.length - 1] || 'Output will appear here.'}>
                {outputLines[outputLines.length - 1] || 'Output will appear here.'}
              </div>
            </div>
            <button type="button" onClick={() => setOutputExpanded(true)} className="shrink-0 rounded-full border border-[#444] px-3 py-1.5 text-[11px] text-[#bbb] hover:text-white">Expand output</button>
          </div>
        </section>

        {error && <p role="alert" className="mt-4 text-[12px] text-[#ef8585]">{error}</p>}
        {message && <p role="status" className="mt-2 text-[12px] text-[#b8c99e]">{message}</p>}

        {potentialMatches.length > 0 && (
          <section role="alert" className="mt-5 rounded-xl border border-amber-400/30 bg-amber-400/[0.07] p-4">
            <div className="text-[13px] font-semibold text-amber-100">Possible similar tracks already in your library</div>
            <p className="mt-1 text-[11px] leading-relaxed text-amber-100/70">
              These matches are based on title, artist and duration metadata. They are warnings, not confirmed duplicates. Existing files will not be changed.
            </p>
            <div className="mt-3 space-y-3">
              {potentialMatches.map((match, index) => (
                <div key={match.existingTrackId + '-' + index} className="rounded-lg border border-white/10 bg-black/20 p-3">
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="min-w-0">
                      <div className="text-[10px] uppercase tracking-wider text-white/40">Selected result</div>
                      <div className="mt-1 truncate text-[12px] font-semibold text-white">{match.selectedTitle}</div>
                      <div className="mt-1 truncate text-[11px] text-white/65">{match.selectedArtist}{match.selectedAlbum ? ' · ' + match.selectedAlbum : ''}</div>
                      <div className="mt-1 text-[10px] text-white/40">{durationLabel(match.selectedDurationMs)}</div>
                    </div>
                    <div className="min-w-0">
                      <div className="text-[10px] uppercase tracking-wider text-white/40">Already in your library</div>
                      <div className="mt-1 truncate text-[12px] font-semibold text-white">{match.existingTitle}</div>
                      <div className="mt-1 truncate text-[11px] text-white/65">{match.existingArtist}{match.existingAlbum ? ' · ' + match.existingAlbum : ''}</div>
                      <div className="mt-1 text-[10px] text-white/40">{durationLabel(match.existingDurationMs)}</div>
                      {match.existingRelativePath && <div className="mt-1 break-all text-[10px] text-white/35">{match.existingRelativePath}</div>}
                    </div>
                  </div>
                  <div className="mt-2 flex flex-wrap items-center gap-2 border-t border-white/10 pt-2 text-[10px]">
                    <span className="rounded-full bg-amber-300/10 px-2 py-1 text-amber-100">{match.confidence} · {Math.round(match.similarity * 100)}%</span>
                    <span className="text-white/55">{match.reason}</span>
                  </div>
                </div>
              ))}
            </div>
            <div className="mt-4 flex flex-wrap justify-end gap-2">
              <button type="button" onClick={() => { setPotentialMatches([]); setMessage('Download cancelled. No files were changed.') }} className="rounded-full border border-white/15 px-4 py-2 text-[11px] text-white/70 hover:text-white">Cancel download</button>
              <button type="button" onClick={() => handleDownload(true)} disabled={downloading} className="rounded-full bg-accent px-4 py-2 text-[11px] font-semibold text-black disabled:opacity-40">Download anyway</button>
            </div>
          </section>
        )}

        {results.length > 0 && (
          <div className="mt-6">
            <div className="flex items-center justify-between gap-4">
              <div className="text-[13px] font-semibold">Review matches <span className="text-[#777] font-normal">· {selectedTracks.length} selected across all searches</span></div>
              <button type="button" onClick={handleDownload} disabled={!selectedTracks.length || selectedTracks.length > 100 || downloading}
                className="rounded-full bg-accent text-black font-semibold text-[12px] px-5 py-2.5 disabled:opacity-40">
                {downloading ? 'Downloading…' : 'Download selected (' + selectedTracks.length + ')'}
              </button>
            </div>

            {selectedTracks.length > 100 && <p className="mt-2 text-[11px] text-[#ef8585]">The download limit is 100 tracks per batch. Remove {selectedTracks.length - 100} selection(s) to continue.</p>}

            {selectedTracks.length > 0 && (
              <div className="mt-3 rounded-xl border border-accent/30 bg-[#171717] p-3">
                <div className="mb-2 text-[11px] uppercase tracking-[1.5px] text-[#999]">Selected for download</div>
                <div className="space-y-2">
                  {selectedTracks.map(track => (
                    <div key={track.videoId} className="flex items-center gap-3 rounded-lg bg-[#101010] px-3 py-2">
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[12px] font-medium">{track.title}</div>
                        <div className="truncate text-[10px] text-[#999]">{track.artist}{track.album ? ' · ' + track.album : ''}</div>
                      </div>
                      {progress[track.videoId] && <span className="shrink-0 text-[10px] text-[#b8c99e]">{progress[track.videoId]}</span>}
                      <button type="button" onClick={() => {
                        removeSelectedTrack(track.videoId)
                      }} className="shrink-0 text-[11px] text-[#999] hover:text-white">Remove</button>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {mode === 'multiple' && (
              <div className="mt-3 flex justify-end">
                <button type="button" onClick={selectFirstMatches} disabled={!results.some(result => result.tracks && result.tracks.length)}
                  className="rounded-full border border-[#444] px-4 py-2 text-[11px] text-[#bbb] hover:text-white disabled:opacity-40">Select first match in every search</button>
              </div>
            )}
          </div>
        )}

        <div className="mt-4 space-y-3">
          {results.map(result => {
            const selectedForQuery = (result.tracks || []).filter(track => !!selectedTracksById[track.videoId])
            const previewTrack = selectedForQuery[0] || (result.tracks || [])[0]
            const isCollapsed = !!collapsed[result.query]
            return (
              <section key={result.query} className="rounded-xl border border-[#292929] bg-[#171717] p-4">
                <div className="flex items-center justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="text-[10px] uppercase tracking-[2px] text-[#777]">Search query</div>
                    <h2 className="mt-1 truncate text-[14px] font-semibold">{result.query}</h2>
                    <div className="mt-1 flex items-center gap-2 text-[11px] text-[#999]">
                      {previewTrack?.coverUrl && <img src={previewTrack.coverUrl} alt="" className="h-7 w-7 rounded object-cover" />}
                      <span className="min-w-0 truncate">{selectedForQuery.length ? selectedForQuery.length + ' track(s) selected' : previewTrack ? 'First match: ' + trackLabel(previewTrack) : result.error || 'No matches'}</span>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {selectedForQuery.length > 0 && <button type="button" onClick={() => clearSelection(result.query)} className="text-[11px] text-[#999] hover:text-white">Clear selection</button>}
                    <button type="button" onClick={() => setCollapsedByMode(current => ({ ...current, [mode]: { ...(current[mode] || {}), [result.query]: !isCollapsed } }))}
                      aria-expanded={!isCollapsed} className="rounded-full border border-[#444] px-3 py-1.5 text-[11px] text-[#bbb] hover:text-white">
                      {isCollapsed ? 'Expand' : 'Collapse'}
                    </button>
                  </div>
                </div>
                {!isCollapsed && (
                  <div className="mt-3 space-y-2">
                    {result.error && <p className="text-[12px] text-[#ef8585]">{result.error}</p>}
                    {!result.error && (!result.tracks || result.tracks.length === 0) && <p className="text-[12px] text-[#777]">No song matches found.</p>}
                    {(result.tracks || []).map(track => renderTrack(track, result.query, !!selectedTracksById[track.videoId]))}
                  </div>
                )}
              </section>
            )
          })}
        </div>
      </div>

      {outputExpanded && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
          <div className="flex h-[min(85vh,760px)] w-full max-w-[1100px] flex-col rounded-xl border border-[#444] bg-[#151515] p-4 shadow-2xl">
            <div className="mb-3 flex items-center justify-between gap-3">
              <div className="text-[14px] font-semibold">Search and download output</div>
              <button type="button" onClick={() => setOutputExpanded(false)} className="rounded-full border border-[#444] px-3 py-1.5 text-[11px] text-[#bbb] hover:text-white">Close</button>
            </div>
            <div ref={outputRef} className="min-h-0 flex-1 overflow-auto rounded-lg bg-[#090909] p-3 font-mono text-[11px] leading-relaxed text-[#bbb]">
              {outputLines.length ? outputLines.map((line, index) => <div key={index} className="whitespace-pre-wrap break-words">{line}</div>) : <div className="text-[#777]">No output yet.</div>}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
