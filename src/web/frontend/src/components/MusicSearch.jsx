import { Component, useEffect, useMemo, useRef, useState } from 'react'
import FolderStructureRepair from './FolderStructureRepair'
import { musicCatalogArtworkURL, metadataRepairArtworkURL, acceptTrackMetadataRepair, applyTrackMetadataRepair, browseMetadataRepairLibrary, createAlbumArtworkProposal, createAlbumArtworkURLProposal, createArtistArtworkProposal, createExistingTrackArtworkProposal, createExistingTrackArtworkURLProposal, downloadSearchedTracks, downloadTrackFromURL, previewYouTubeMusicPlaylist, downloadYouTubeMusicPlaylist, fetchSearchMetadataPreview, restoreTrackMetadataRepair, scanLibraryIntegrity, startAndWaitForMusicCatalogScan, searchMusicTracks, startReplayGain, suggestExistingTrackArtwork, suggestExistingTrackYTMusicArtwork, suggestTrackMetadataRepair, suggestTrackRomanisation, autoRomaniseTitle, inspectTrackArtistCredits, researchTrackArtistCredits, previewManualTrackMetadataRepair, uploadSearchArtwork, fetchDuplicateArtistIdentities, reconcileDuplicateArtistIdentity, fetchDuplicateAlbumIdentities, reconcileDuplicateAlbumIdentity } from '../lib/api'

const ARTIST_CREDIT_EDITABLE_FIELDS = ["artist","artist_credit","album_artist","album_artist_credit","original_artist","artist_romanized","artist_translated","artist_alternative","artist_sort","album_artist_sort","composer","performer","conductor","lyricist","arranger","remixer","producer","engineer","writer","orchestra","ensemble","soloist","musicbrainz_artist_id","musicbrainz_album_artist_id"]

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

function hasNonLatin(value) {
  return /[^\p{Script=Latin}\p{P}\p{N}\p{Z}\p{S}\p{M}]/u.test(value || '')
}

function matchesIntegrityTrack(track, filter) {
  const query = filter.trim().toLocaleLowerCase()
  if (!query) return true
  return [track.title, track.artist, track.album, track.album_artist].some(value => String(value || '').toLocaleLowerCase().includes(query))
}

function extractRomanisedTitleSuffix(title) {
  const value = String(title || '').trim()
  // Require whitespace around the separator: hyphens inside words such as
  // CHINCHIRO-RHYTHM are part of the romanised title, not split points.
  const match = value.match(/\s+[-‐‑‒–—]\s+(.+)$/u)
  return match ? match[1].trim() : ''
}

function imageArea(dimensions) {
  return dimensions && dimensions.width && dimensions.height ? dimensions.width * dimensions.height : 0
}


class LibraryIntegrityReportBoundary extends Component {
  state = { error: null }

  static getDerivedStateFromError(error) {
    return { error }
  }

  componentDidCatch(error, info) {
    console.error('Library integrity report rendering failed', error, info?.componentStack)
  }

  render() {
    if (this.state.error) {
      return <div role="alert" className="mt-4 rounded-lg border border-[#8b5555] bg-[#2a1717] p-3 text-[11px] text-[#ffd0d0]">
        The scan returned, but Explo could not render its results. The rest of the application is still available.
        <div className="mt-1 break-words text-[10px] text-[#e7aaaa]">{this.state.error.message || String(this.state.error)}</div>
      </div>
    }
    return this.props.children
  }
}

function ArtworkPreview({ kind = 'track', id, path, src }) {
  const imageSource = src || (path ? metadataRepairArtworkURL(path) : (id ? musicCatalogArtworkURL(kind, id) : ''))
  const [failed, setFailed] = useState(!imageSource)
  if (failed) return <div aria-label="Embedded artwork unavailable" title="No embedded or catalogue artwork available" className="flex h-12 w-12 shrink-0 items-center justify-center rounded-lg border border-white/10 bg-white/[0.04] text-[8px] text-white/40">No cover</div>
  return <img
    src={imageSource}
    alt="Embedded cover artwork"
    loading="lazy"
    onError={() => setFailed(true)}
    className="h-12 w-12 shrink-0 rounded-lg bg-white/[0.06] object-cover"
  />
}

function ArtistCreditComposer({ value, onChange, label, secondary = true }) {
  const [primary, setPrimary] = useState(() => [{ name: value || '' }])
  const [featured, setFeatured] = useState([])
  const lastEmittedValue = useRef(value || '')
  useEffect(() => {
    const nextValue = value || ''
    if (nextValue === lastEmittedValue.current) return
    lastEmittedValue.current = nextValue
    setPrimary([{ name: nextValue }])
    setFeatured([])
  }, [value])
  const updateCredit = (nextPrimary, nextFeatured) => {
    const names = nextPrimary.map(row => row.name.trim()).filter(Boolean)
    let credit = names.join(' & ')
    if (!credit) return
    for (const row of nextFeatured) {
      const name = row.name.trim()
      if (!name) continue
      const affix = row.affix === 'Custom' ? (row.customAffix || '').trim() : (row.affix || 'feat.')
      credit += affix ? ' ' + affix + ' ' + name : ' & ' + name
    }
    lastEmittedValue.current = credit
    onChange(credit)
  }
  const changePrimary = (index, name) => {
    const next = primary.map((row, i) => i === index ? { ...row, name } : row)
    setPrimary(next)
    updateCredit(next, featured)
  }
  const changeFeatured = (index, key, value) => {
    const next = featured.map((row, i) => i === index ? { ...row, [key]: value } : row)
    setFeatured(next)
    updateCredit(primary, next)
  }
  return <div className="space-y-2">
    <div className="text-[9px] uppercase tracking-wider text-[#999]">{label}</div>
    <div className="space-y-1.5">
      {primary.map((row, index) => <div key={index} className="flex items-center gap-2">
        <input aria-label={label + ' primary artist ' + (index + 1)} value={row.name} onChange={event => changePrimary(index, event.target.value)} placeholder="Primary artist name" className="min-w-0 flex-1 rounded border border-[#444] bg-[#181818] px-2 py-2 text-[11px] normal-case text-white" />
        {primary.length > 1 && <button type="button" onClick={() => { const next = primary.filter((_, i) => i !== index); setPrimary(next); updateCredit(next, featured) }} className="rounded border border-white/10 px-2 py-2 text-[10px] text-white/60">Remove</button>}
      </div>)}
      {value && primary.length === 1 && primary[0].name === value && <button type="button" onClick={() => setPrimary([{ name: '' }])} className="rounded border border-white/15 px-2 py-1 text-[10px] text-white/70">Edit as separate artists</button>}
      <button type="button" onClick={() => setPrimary(current => [...current, { name: '' }])} className="rounded border border-white/15 px-2 py-1 text-[10px] text-white/70">+ Add primary artist</button>
      {value && primary.length === 1 && primary[0].name === value && <p className="text-[9px] text-white/40">The existing credit remains unchanged until you enter a replacement name and preview it.</p>}
    </div>
    {secondary && <div className="space-y-1.5 border-t border-white/10 pt-2">
      <div className="text-[9px] uppercase tracking-wider text-[#999]">Secondary / featured artists</div>
      {featured.map((row, index) => <div key={index} className="grid grid-cols-1 gap-1.5 sm:grid-cols-[minmax(0,1fr)_130px_minmax(0,1fr)_auto]">
        <input aria-label={'Featured artist ' + (index + 1)} value={row.name} onChange={event => changeFeatured(index, 'name', event.target.value)} placeholder="Artist name" className="min-w-0 rounded border border-[#444] bg-[#181818] px-2 py-2 text-[11px] text-white" />
        <select aria-label="Artist affix" value={row.affix || 'feat.'} onChange={event => changeFeatured(index, 'affix', event.target.value)} className="rounded border border-[#444] bg-[#181818] px-2 py-2 text-[11px] text-white">
          {['feat.','featuring','ft.','with','vs.','presents','Custom'].map(option => <option key={option} value={option}>{option}</option>)}
        </select>
        {row.affix === 'Custom' && <input aria-label="Custom artist affix" value={row.customAffix || ''} onChange={event => changeFeatured(index, 'customAffix', event.target.value)} placeholder="Custom affix" className="min-w-0 rounded border border-[#444] bg-[#181818] px-2 py-2 text-[11px] text-white" />}
        <button type="button" onClick={() => { const next = featured.filter((_, i) => i !== index); setFeatured(next); updateCredit(primary, next) }} className="rounded border border-white/10 px-2 py-2 text-[10px] text-white/60">Remove</button>
      </div>)}
      <button type="button" onClick={() => setFeatured(current => [...current, { name: '', affix: 'feat.' }])} className="rounded border border-white/15 px-2 py-1 text-[10px] text-white/70">+ Add secondary artist</button>
      <p className="text-[9px] text-white/40">Blank rows are ignored. Existing credits are kept as one exact entry until you edit them; punctuation inside artist names is never split automatically.</p>
    </div>}
  </div>
}

export default function MusicSearch({ initialPage = 'find' }) {
  const [page] = useState(initialPage)
  const [mode, setMode] = useState('single')
  const [repairMessageByPath, setRepairMessageByPath] = useState({})
  const [replayGainConfirm, setReplayGainConfirm] = useState(false)
  const replayGainButtonRef = useRef(null)
  const [singleQuery, setSingleQuery] = useState('')
  const [multipleQueries, setMultipleQueries] = useState('')
  const [directVideoURL, setDirectVideoURL] = useState('')
  const [directURLTitleOverride, setDirectURLTitleOverride] = useState('')
  const [directURLMetadata, setDirectURLMetadata] = useState({ artist: '', album: '', album_artist: '', date: '', genre: '' })
  const [directURLCoverURL, setDirectURLCoverURL] = useState('')
  const [directURLLookupBusy, setDirectURLLookupBusy] = useState(false)
  const [directURLLookupMessage, setDirectURLLookupMessage] = useState('')
  const [directURLAdvancedOpen, setDirectURLAdvancedOpen] = useState(false)
  const [directURLLoading, setDirectURLLoading] = useState(false)
  const [playlistPreview, setPlaylistPreview] = useState(null)
  const [playlistSelectedById, setPlaylistSelectedById] = useState({})
  const [playlistLoading, setPlaylistLoading] = useState(false)
  const [potentialMatchSource, setPotentialMatchSource] = useState('search')
  const [results, setResults] = useState([])
  const [selectedTracksById, setSelectedTracksById] = useState({})
  const [trackOptions, setTrackOptions] = useState({})
  const [metadataPreview, setMetadataPreview] = useState({})
  const [imageDimensions, setImageDimensions] = useState({})
  const [collapsed, setCollapsed] = useState({})
  const [loading, setLoading] = useState(false)
  const [downloading, setDownloading] = useState(false)
  const [runKind, setRunKind] = useState('download')
  const [activeTracks, setActiveTracks] = useState([])
  const [progress, setProgress] = useState({})
  const [artistCreditReviewById, setArtistCreditReviewById] = useState({})
  const [outputLines, setOutputLines] = useState([])
  const [outputExpanded, setOutputExpanded] = useState(false)
  const outputRef = useRef(null)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [replayGainError, setReplayGainError] = useState('')
  const [replayGainMessage, setReplayGainMessage] = useState('')
  const [potentialMatches, setPotentialMatches] = useState([])
  const [allowCoverDownloads, setAllowCoverDownloads] = useState(false)
  const [coverDownloadOverrideRequired, setCoverDownloadOverrideRequired] = useState(false)
  const [integrityReport, setIntegrityReport] = useState(null)
  const [duplicateArtistGroups, setDuplicateArtistGroups] = useState([])
  const [duplicateAlbumGroups, setDuplicateAlbumGroups] = useState([])
  const [duplicateAlbumCanonical, setDuplicateAlbumCanonical] = useState({})
  const [duplicateAlbumLoading, setDuplicateAlbumLoading] = useState(false)
  const [duplicateAlbumBusy, setDuplicateAlbumBusy] = useState({})
  const [duplicateAlbumError, setDuplicateAlbumError] = useState('')
  const [duplicateAlbumMessage, setDuplicateAlbumMessage] = useState('')
  const [duplicateAlbumPending, setDuplicateAlbumPending] = useState(null)
  const [duplicateArtistCanonical, setDuplicateArtistCanonical] = useState({})
  const [duplicateArtistLoading, setDuplicateArtistLoading] = useState(false)
  const [duplicateArtistBusy, setDuplicateArtistBusy] = useState({})
  const [duplicateArtistError, setDuplicateArtistError] = useState('')
  const [duplicateArtistMessage, setDuplicateArtistMessage] = useState('')
  const [duplicateArtistScanBusy, setDuplicateArtistScanBusy] = useState(false)
  const [integrityFilter, setIntegrityFilter] = useState('')
  const [artistRepairByPath, setArtistRepairByPath] = useState({})
  const [romanisationInputByPath, setRomanisationInputByPath] = useState({})
  const [translationInputByPath, setTranslationInputByPath] = useState({})
  const [combinedTitleByPath, setCombinedTitleByPath] = useState({})
  const [integrityLoading, setIntegrityLoading] = useState(false)
  const [integrityVisible, setIntegrityVisible] = useState({ romanisation: 100, artwork: 100, artist: 100, missing: 100, duplicates: 50 })
  const [integrityError, setIntegrityError] = useState('')
  const [repairByPath, setRepairByPath] = useState({})
  const [repairLoading, setRepairLoading] = useState({})
  const [manualRepairOpen, setManualRepairOpen] = useState({})
  const [manualRepairValues, setManualRepairValues] = useState({})
  const [artworkSuggestionByPath, setArtworkSuggestionByPath] = useState({})
  const [ytMusicArtworkSuggestionByPath, setYtMusicArtworkSuggestionByPath] = useState({})
  const [artworkProposalByPath, setArtworkProposalByPath] = useState({})
  const [artworkRepairLoading, setArtworkRepairLoading] = useState({})
  const [customArtworkPreviewByPath, setCustomArtworkPreviewByPath] = useState({})
  const [directTrackPath, setDirectTrackPath] = useState('')
  const [directTrackProposal, setDirectTrackProposal] = useState(null)
  const [directTrackLoading, setDirectTrackLoading] = useState(false)
  const [directManualOpen, setDirectManualOpen] = useState(false)
  const [directManualValues, setDirectManualValues] = useState({})
  const [repairMode, setRepairMode] = useState('single')
  const [browserOpen, setBrowserOpen] = useState(false)
  const [browserPath, setBrowserPath] = useState('')
  const [browserEntries, setBrowserEntries] = useState([])
  const [browserLoading, setBrowserLoading] = useState(false)
  const [browserError, setBrowserError] = useState('')
  const [selectedAlbum, setSelectedAlbum] = useState(null)
  const [selectedArtist, setSelectedArtist] = useState(null)
  const [albumLoading, setAlbumLoading] = useState(false)
  const [albumMessage, setAlbumMessage] = useState('')
  const [albumManualOpen, setAlbumManualOpen] = useState(false)
  const [albumManualValues, setAlbumManualValues] = useState({})
  const [artistMessage, setArtistMessage] = useState('')

  const selectedTracks = useMemo(() => Object.values(selectedTracksById), [selectedTracksById])
  const filteredRomanisationNeeded = useMemo(
    () => (integrityReport?.romanisation_needed || []).filter(track => matchesIntegrityTrack(track, integrityFilter)),
    [integrityReport, integrityFilter]
  )
  const filteredMissingArtwork = useMemo(
    () => (integrityReport?.missing_artwork || []).filter(track => matchesIntegrityTrack(track, integrityFilter)),
    [integrityReport, integrityFilter]
  )
  const filteredArtistCreditIssues = useMemo(
    () => (integrityReport?.artist_credit_issues || []).filter(track => matchesIntegrityTrack(track, integrityFilter)),
    [integrityReport, integrityFilter]
  )
  const filteredMissingMetadata = useMemo(
    () => (integrityReport?.missing_metadata || []).filter(track => matchesIntegrityTrack(track, integrityFilter)),
    [integrityReport, integrityFilter]
  )
  const filteredDuplicateGroups = useMemo(
    () => (integrityReport?.duplicates || []).filter(group => (group.tracks || []).some(track => matchesIntegrityTrack(track, integrityFilter))),
    [integrityReport, integrityFilter]
  )

  useEffect(() => {
    if (!replayGainConfirm) return undefined
    const cancelConfirmation = event => {
      if (!replayGainButtonRef.current?.contains(event.target)) setReplayGainConfirm(false)
    }
    document.addEventListener('pointerdown', cancelConfirmation)
    return () => document.removeEventListener('pointerdown', cancelConfirmation)
  }, [replayGainConfirm])

  function updateTrackOption(videoId, patch) {
    setTrackOptions(current => ({ ...current, [videoId]: { ...(current[videoId] || {}), ...patch } }))
  }

  async function toggleTrackDetails(track) {
    const current = trackOptions[track.videoId] || {}
    const opening = !current.expanded
    updateTrackOption(track.videoId, { expanded: opening })
    if (!opening) return
    if (metadataPreview[track.videoId]?.loaded || metadataPreview[track.videoId]?.loading) return
    setMetadataPreview(currentState => ({ ...currentState, [track.videoId]: { loading: true } }))
    try {
      const preview = await fetchSearchMetadataPreview(track)
      setMetadataPreview(currentState => ({ ...currentState, [track.videoId]: { loaded: true, preview } }))
    } catch (err) {
      setMetadataPreview(currentState => ({ ...currentState, [track.videoId]: { error: err.message || 'Metadata lookup failed.' } }))
    }
  }

  function handleArtworkImageLoad(videoId, source, event) {
    const dimensions = { width: event.currentTarget.naturalWidth, height: event.currentTarget.naturalHeight }
    const nextDimensions = { ...(imageDimensions[videoId] || {}), [source]: dimensions }
    setImageDimensions(current => ({ ...current, [videoId]: { ...(current[videoId] || {}), [source]: dimensions } }))
    const options = trackOptions[videoId] || {}
    if (!options.coverManuallySelected) {
      const ytArea = imageArea(nextDimensions.ytmusic)
      const mbArea = imageArea(nextDimensions.musicbrainz)
      const best = mbArea > ytArea ? 'musicbrainz' : 'ytmusic'
      setTrackOptions(currentOptions => ({
        ...currentOptions,
        [videoId]: { ...(currentOptions[videoId] || {}), coverChoice: best },
      }))
    }
  }

  async function handleArtworkUpload(track, file) {
    if (!file) return
    try {
      const uploaded = await uploadSearchArtwork(file)
      updateTrackOption(track.videoId, {
        customCoverPath: uploaded.coverPath,
        customCoverName: file.name,
        customCoverDimensions: { width: uploaded.width, height: uploaded.height },
        coverChoice: 'custom',
        coverManuallySelected: true,
      })
      setMessage('Custom cover art uploaded for ' + track.title + '.')
    } catch (err) {
      setError(err.message || 'Could not upload custom cover art.')
    }
  }

  function selectedCover(track) {
    const options = trackOptions[track.videoId] || {}
    const preview = metadataPreview[track.videoId]?.preview
    const choice = options.coverChoice || (track.coverUrl ? 'ytmusic' : (preview?.coverUrl ? 'musicbrainz' : 'ytmusic'))
    if (choice === 'custom' && options.customCoverPath) return { coverUrl: '', coverPath: options.customCoverPath }
    if (choice === 'musicbrainz' && preview?.coverUrl) return { coverUrl: preview.coverUrl, coverPath: '' }
    return { coverUrl: track.coverUrl || '', coverPath: '' }
  }

  function prepareTrackForDownload(track) {
    const options = trackOptions[track.videoId] || {}
    const preview = metadataPreview[track.videoId]?.preview
    const cover = selectedCover(track)
    // A provider-verified romanization is the default title suffix. An explicit
    // "Keep original only" selection remains authoritative and disables it.
    const titleSuffixType = Object.prototype.hasOwnProperty.call(options, 'titleSuffixType')
      ? options.titleSuffixType
      : (track.titleRomanized ? 'romanized' : 'none')
    const titleSuffix = Object.prototype.hasOwnProperty.call(options, 'titleSuffix')
      ? options.titleSuffix
      : (titleSuffixType === 'romanized' ? track.titleRomanized : '')
    return {
      ...track,
      ...cover,
      titleSuffix: titleSuffix || '',
      titleSuffixType: titleSuffix ? titleSuffixType : '',
      titleSuffixApproved: !!(titleSuffix && titleSuffixType !== 'none'),
      fullTitleOverride: String(options.fullTitleOverride || '').trim(),
      filenameOverride: String(options.filenameOverride || '').trim(),
      artistSuffix: options.artistSuffix || '',
      artistSuffixType: options.artistSuffix ? (options.artistSuffixType || '') : '',
      artistSuffixApproved: !!(options.artistSuffix && options.artistSuffixType && options.artistSuffixType !== 'none'),
      musicBrainzTrackId: preview?.recordingId || '',
    }
  }

  function selectTrack(_query, track) {
    setPotentialMatches([])
    setMessage('')
    setSelectedTracksById(current => {
      const next = { ...current }
      if (next[track.videoId]) delete next[track.videoId]
      else next[track.videoId] = track
      return next
    })
  }

  function clearSelection(query) {
    setPotentialMatches([])
    setMessage('')
    const result = results.find(item => item.query === query)
    if (!result) return
    const resultIDs = new Set((result.tracks || []).map(track => track.videoId))
    setSelectedTracksById(current => Object.fromEntries(Object.entries(current).filter(([id]) => !resultIDs.has(id))))
  }

  function removeSelectedTrack(videoId) {
    setPotentialMatches([])
    setMessage('')
    setSelectedTracksById(current => {
      const next = { ...current }
      delete next[videoId]
      return next
    })
  }

  function changeMode(nextMode) {
    setMode(nextMode)
    setPotentialMatches([])
    setError('')
    setMessage('')
    // Results and selected tracks intentionally survive mode changes.
  }

  function clearSearchResults(searchModeToClear) {
    // Clear only the result set whose control was clicked. Results from the
    // other search mode and all independently stored download selections stay intact.
    const remaining = results.filter(item => item.searchMode !== searchModeToClear)
    setResults(remaining)
    const remainingQueries = new Set(remaining.map(item => item.query))
    setCollapsed(current => Object.fromEntries(
      Object.entries(current).filter(([query]) => remainingQueries.has(query))
    ))
    setPotentialMatches([])
    setMessage('Previous ' + (searchModeToClear === 'single' ? 'single-track' : 'multi-track') + ' search results cleared. Your selected tracks have been kept.')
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
    setPotentialMatches([])
    setError('')
    setMessage('')
    setOutputLines(current => [...current, 'Searching YouTube Music: ' + queries.join(' · ')].slice(-500))
    try {
      const response = await searchMusicTracks(queries)
      const incoming = (response.results || []).map(item => ({ ...item, searchMode: mode }))
      setResults(current => {
        const incomingQueries = new Set(incoming.map(item => item.query))
        // Put this search batch first while replacing any older result for the
        // same query instead of leaving duplicate cards behind.
        return [...incoming, ...current.filter(item => !incomingQueries.has(item.query))]
      })
      setCollapsed(current => {
        const next = { ...current }
        for (const item of incoming) next[item.query] = false
        return next
      })
      const hasMatches = incoming.some(item => item.tracks && item.tracks.length)
      const hasErrors = incoming.some(item => item.error)
      if (hasMatches) {
        setMessage('Search results added. Your previous selections have been kept.')
        // Clear only after a completed search has returned usable results;
        // selected tracks live independently and are intentionally retained.
        if (mode === 'single') setSingleQuery('')
        else setMultipleQueries('')
      } else if (hasErrors) {
        setMessage('One or more searches failed. Your search text has been kept so you can retry.')
      } else {
        setMessage('No song matches were found. Try a more specific title or include the artist.')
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
      if (result.searchMode === 'multiple' && result.tracks && result.tracks.length) {
        const first = result.tracks[0]
        additions[first.videoId] = first
      }
    }
    if (!Object.keys(additions).length) return
    setPotentialMatches([])
    setMessage('')
    setSelectedTracksById(current => ({ ...current, ...additions }))
    setMessage('Selected the first match for each search with results.')
  }

  async function loadMetadataBrowser(path = '') {
    setBrowserLoading(true)
    setBrowserError('')
    try {
      const result = await browseMetadataRepairLibrary(path)
      setBrowserPath(result.path || '')
      setBrowserEntries(result.entries || [])
      setBrowserOpen(true)
    } catch (err) {
      setBrowserError(err.message || 'Could not browse the private music folder.')
      setBrowserEntries([])
    } finally {
      setBrowserLoading(false)
    }
  }

  function selectBrowserTrack(entry) {
    setDirectTrackPath(entry.path)
    setDirectTrackProposal(null)
    setDirectManualOpen(false)
    setDirectManualValues({})
    setArtworkSuggestionByPath(current => ({ ...current, [entry.path]: undefined }))
    setBrowserOpen(false)
  }

  async function selectBrowserAlbum() {
    setBrowserLoading(true)
    setBrowserError('')
    try {
      const result = await browseMetadataRepairLibrary(browserPath, true)
      const tracks = result.audio_tracks || []
      if (!tracks.length) {
        setBrowserError('This folder does not contain any supported audio tracks, including nested disc folders.')
        return
      }
      const album = { path: browserPath, tracks: tracks.map(entry => entry.path) }
    setSelectedAlbum(album)
    setDirectTrackPath(tracks[0].path)
    setRepairByPath({})
    setRepairMessageByPath({})
    setArtworkSuggestionByPath({})
    setYtMusicArtworkSuggestionByPath({})
    setArtworkProposalByPath({})
    setCustomArtworkPreviewByPath({})
    setAlbumMessage(tracks.length + ' audio tracks selected from this folder.')
    setAlbumManualOpen(false)
    setAlbumManualValues({})
      setBrowserOpen(false)
    } catch (err) {
      setBrowserError(err.message || 'Could not enumerate tracks in this album folder.')
    } finally {
      setBrowserLoading(false)
    }
  }

  async function selectBrowserArtist() {
    setBrowserLoading(true)
    setBrowserError('')
    try {
      const result = await browseMetadataRepairLibrary(browserPath, true)
      const tracks = result.audio_tracks || []
      if (!tracks.length) {
        setBrowserError('This folder does not contain any supported audio tracks, including nested album folders.')
        return
      }
      setSelectedArtist({ path: browserPath, tracks: tracks.map(entry => entry.path) })
      setSelectedAlbum(null)
      setDirectTrackPath(tracks[0].path)
      setArtworkProposalByPath(current => ({ ...current, [browserPath]: undefined }))
      setCustomArtworkPreviewByPath(current => ({ ...current, [browserPath]: undefined }))
      setArtistMessage(tracks.length + ' audio tracks found under this artist folder.')
      setBrowserOpen(false)
    } catch (err) {
      setBrowserError(err.message || 'Could not enumerate tracks in this artist folder.')
    } finally {
      setBrowserLoading(false)
    }
  }

  async function handleUploadArtistArtwork(file) {
    if (!file || !selectedArtist?.tracks?.length) return
    const key = selectedArtist.path || '.'
    setArtworkRepairLoading(current => ({ ...current, [key]: true }))
    setArtistMessage('')
    try {
      const preview = await new Promise((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(reader.result)
        reader.onerror = () => reject(new Error('Could not preview the selected artwork.'))
        reader.readAsDataURL(file)
      })
      const uploaded = await uploadSearchArtwork(file)
      const proposal = await createArtistArtworkProposal(selectedArtist.tracks[0], selectedArtist.path, uploaded.coverPath)
      setCustomArtworkPreviewByPath(current => ({ ...current, [key]: { src: preview, width: uploaded.width, height: uploaded.height } }))
      setArtworkProposalByPath(current => ({ ...current, [key]: proposal }))
    } catch (err) {
      setArtistMessage(err.message || 'Could not upload artist artwork.')
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [key]: false }))
    }
  }

  async function handleFindAlbumMetadata() {
    if (!selectedAlbum?.tracks?.length) return
    setAlbumLoading(true)
    setAlbumMessage('Looking up metadata for ' + selectedAlbum.tracks.length + ' tracks…')
    setRepairByPath({})
    setRepairMessageByPath({})
    let ready = 0
    for (const path of selectedAlbum.tracks) {
      try {
        const proposal = await suggestTrackMetadataRepair(path)
        setRepairByPath(current => ({ ...current, [path]: proposal }))
        setRepairMessageByPath(current => ({ ...current, [path]: proposal.message || '' }))
      } catch (err) {
        setRepairMessageByPath(current => ({ ...current, [path]: err.message || 'Metadata lookup failed.' }))
      }
      ready++
      setAlbumMessage('Metadata lookup completed for ' + ready + ' of ' + selectedAlbum.tracks.length + ' tracks.')
    }
    setAlbumLoading(false)
  }

  async function handlePreviewAlbumMetadata() {
    if (!selectedAlbum?.tracks?.length) return
    const metadata = Object.fromEntries(
      ['album','album_artist','date','original_date','genre','musicbrainz_album_id','musicbrainz_release_group_id']
        .filter(key => String(albumManualValues[key] || '').trim())
        .map(key => [key, String(albumManualValues[key]).trim()])
    )
    if (!Object.keys(metadata).length) {
      setAlbumMessage('Enter at least one album-level metadata value.')
      return
    }
    setAlbumLoading(true)
    setAlbumMessage('Preparing album metadata previews…')
    for (const path of selectedAlbum.tracks) {
      try {
        const proposal = await previewManualTrackMetadataRepair(path, metadata)
        setRepairByPath(current => ({ ...current, [path]: proposal }))
        setRepairMessageByPath(current => ({ ...current, [path]: '' }))
      } catch (err) {
        setRepairMessageByPath(current => ({ ...current, [path]: err.message || 'Could not prepare this track.' }))
      }
    }
    setAlbumLoading(false)
    setAlbumMessage('Album metadata previews are ready where changes were detected. Review each track before applying.')
  }

  async function handleFindAlbumArtwork() {
    if (!selectedAlbum?.tracks?.length) return
    const key = selectedAlbum.path || '.'
    setArtworkRepairLoading(current => ({ ...current, [key]: true }))
    setAlbumMessage('')
    try {
      const suggestion = await suggestExistingTrackArtwork(selectedAlbum.tracks[0])
      setArtworkSuggestionByPath(current => ({ ...current, [key]: suggestion }))
      if (!suggestion.found || !suggestion.coverUrl) setAlbumMessage('MusicBrainz did not return album artwork for this release.')
    } catch (err) {
      setAlbumMessage(err.message || 'Album artwork lookup failed.')
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [key]: false }))
    }
  }

  async function handleUseAlbumArtwork() {
    const key = selectedAlbum?.path || '.'
    const suggestion = artworkSuggestionByPath[key]
    if (!suggestion?.coverUrl) return
    setArtworkRepairLoading(current => ({ ...current, [key]: true }))
    try {
      const proposal = await createAlbumArtworkURLProposal(selectedAlbum.tracks[0], selectedAlbum.path, suggestion.coverUrl)
      setArtworkProposalByPath(current => ({ ...current, [key]: proposal }))
    } catch (err) {
      setAlbumMessage(err.message || 'Could not prepare album artwork.')
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [key]: false }))
    }
  }

  async function handleUploadAlbumArtwork(file) {
    if (!file || !selectedAlbum?.tracks?.length) return
    const key = selectedAlbum.path || '.'
    setArtworkRepairLoading(current => ({ ...current, [key]: true }))
    try {
      const preview = await new Promise((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(reader.result)
        reader.onerror = () => reject(new Error('Could not preview the selected artwork.'))
        reader.readAsDataURL(file)
      })
      const uploaded = await uploadSearchArtwork(file)
      const proposal = await createAlbumArtworkProposal(selectedAlbum.tracks[0], selectedAlbum.path, uploaded.coverPath)
      setCustomArtworkPreviewByPath(current => ({ ...current, [key]: { src: preview, width: uploaded.width, height: uploaded.height } }))
      setArtworkProposalByPath(current => ({ ...current, [key]: proposal }))
    } catch (err) {
      setAlbumMessage(err.message || 'Could not upload album artwork.')
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [key]: false }))
    }
  }

  async function loadArtistCreditIssue(track) {
    const path = track.path
    setArtistRepairByPath(current => ({ ...current, [path]: { ...(current[path] || {}), loading: true, message: '' } }))
    try {
      const result = await inspectTrackArtistCredits(path)
      const fields = Object.fromEntries(ARTIST_CREDIT_EDITABLE_FIELDS.map(field => [field, result.fields?.[field] || '']))
      setArtistRepairByPath(current => ({ ...current, [path]: { fields, original: { ...fields }, research: null, proposal: null, loading: false, message: 'Credits loaded. Edit the primary and secondary credits, then preview the changes.' } }))
    } catch (err) {
      setArtistRepairByPath(current => ({ ...current, [path]: { ...(current[path] || {}), loading: false, message: err.message || 'Could not inspect artist credits.' } }))
    }
  }

  function updateArtistRepairField(path, field, value) {
    setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], fields: { ...(current[path]?.fields || {}), [field]: value }, proposal: null, message: '' } }))
  }

  async function researchArtistCreditIssue(track, field) {
    const path = track.path
    setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], loading: true, message: '' } }))
    try {
      const result = await researchTrackArtistCredits(path, field)
      setArtistRepairByPath(current => {
        const previous = current[path] || {}
        const credits = { ...(previous.research?.credits || {}), ...(result.credits || {}) }
        const incomplete = Object.values(result.credits || {}).some(credit => !credit.complete)
        return { ...current, [path]: { ...previous, research: { ...result, credits }, loading: false, message: incomplete ? 'MusicBrainz lookup was incomplete. No suggestion was applied.' : 'Research completed for ' + (field === 'artist' ? 'primary artist' : 'album artist') + '. Choose a suggestion explicitly if it matches.' } }
      })
    } catch (err) {
      setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], loading: false, message: err.message || 'Artist-credit research failed.' } }))
    }
  }

  function useArtistRepairCandidate(path, field, candidate) {
    const credit = (candidate.artists || []).map(artist => artist.name + (artist.join_phrase || '')).join('')
    updateArtistRepairField(path, field, credit)
    setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], message: 'Alternative copied into the editor. Preview it before applying.' } }))
  }

  async function previewArtistCreditIssue(track) {
    const path = track.path
    const state = artistRepairByPath[path]
    if (!state?.fields || state.loading) return
    const metadata = Object.fromEntries(ARTIST_CREDIT_EDITABLE_FIELDS
      .filter(field => Object.prototype.hasOwnProperty.call(state.fields, field) && String(state.fields[field] || '') !== String(state.original?.[field] || ''))
      .map(field => [field, String(state.fields[field] || '').trim()]))
    if (!Object.keys(metadata).length) {
      setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], message: 'No artist-credit fields have changed.' } }))
      return
    }
    setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], loading: true, message: '' } }))
    try {
      const proposal = await previewManualTrackMetadataRepair(path, metadata)
      setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], proposal, loading: false, message: 'Review every proposed tag change. Nothing has been written yet.' } }))
    } catch (err) {
      setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], loading: false, message: err.message || 'Could not prepare artist-credit changes.' } }))
    }
  }

  async function decideArtistCreditIssue(track, action) {
    const path = track.path
    const proposal = artistRepairByPath[path]?.proposal
    if (!proposal?.id || artistRepairByPath[path]?.loading) return
    setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], loading: true, message: '' } }))
    try {
      const updated = action === 'apply'
        ? await applyTrackMetadataRepair(proposal.id)
        : action === 'accept'
          ? await acceptTrackMetadataRepair(proposal.id)
          : await restoreTrackMetadataRepair(proposal.id)
      setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], proposal: updated, loading: false, message: action === 'apply' ? 'Artist-credit tags applied with a backup. Accept to keep them or restore the original.' : action === 'accept' ? 'Artist-credit changes accepted.' : 'Original artist-credit tags restored.' } }))
      if (action === 'accept') {
        try {
          await startMusicCatalogScan()
          setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], message: 'Changes accepted and a catalogue scan was started. Run the integrity scan again after it completes to refresh this list.' } }))
        } catch (scanError) {
          setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], message: 'Artist-credit changes were accepted, but the catalogue scan could not be started. Start a library scan manually. ' + (scanError.message || '') } }))
        }
      }
    } catch (err) {
      setArtistRepairByPath(current => ({ ...current, [path]: { ...current[path], loading: false, message: err.message || 'Artist-credit repair action failed.' } }))
    }
  }

  async function handleDirectTrackSuggest() {
    const path = directTrackPath.trim()
    if (!path) {
      setIntegrityError('Enter a path relative to your music folder.')
      return
    }
    setDirectTrackLoading(true)
    setIntegrityError('')
    try {
      const proposal = await suggestTrackMetadataRepair(path)
      setDirectTrackProposal(proposal)
      setDirectManualOpen(false)
    } catch (err) {
      setIntegrityError(path + ': ' + (err.message || 'Could not prepare metadata repair.'))
    } finally {
      setDirectTrackLoading(false)
    }
  }

  async function handleDirectManualRepair() {
    const path = directTrackPath.trim()
    const metadata = Object.fromEntries(['title','artist','album','date','genre','track','disc'].filter(key => String(directManualValues[key] || '').trim()).map(key => [key, String(directManualValues[key]).trim()]))
    if (!path || !Object.keys(metadata).length) {
      setIntegrityError('Enter a track path and at least one metadata value.')
      return
    }
    setDirectTrackLoading(true)
    setIntegrityError('')
    try {
      const proposal = await previewManualTrackMetadataRepair(path, metadata)
      setDirectTrackProposal(proposal)
      setDirectManualOpen(false)
    } catch (err) {
      setIntegrityError(path + ': ' + (err.message || 'Could not create manual metadata proposal.'))
    } finally {
      setDirectTrackLoading(false)
    }
  }

  async function handleDirectRepairDecision(action) {
    if (!directTrackProposal) return
    setDirectTrackLoading(true)
    setIntegrityError('')
    try {
      const updated = action === 'apply'
        ? await applyTrackMetadataRepair(directTrackProposal.id)
        : action === 'accept'
          ? await acceptTrackMetadataRepair(directTrackProposal.id)
          : await restoreTrackMetadataRepair(directTrackProposal.id)
      setDirectTrackProposal(updated)
    } catch (err) {
      setIntegrityError(directTrackPath + ': ' + (err.message || 'Metadata repair action failed.'))
    } finally {
      setDirectTrackLoading(false)
    }
  }

  function showMoreIntegrityResults(section, amount = 100) {
    setIntegrityVisible(current => ({ ...current, [section]: (current[section] || 0) + amount }))
  }

  async function handleIntegrityScan() {
    setIntegrityLoading(true)
    setIntegrityVisible({ romanisation: 100, artwork: 100, artist: 100, missing: 100, duplicates: 50 })
    setIntegrityError('')
    setIntegrityReport(null)
    setRepairByPath({})
    setRepairMessageByPath({})
    setRepairLoading({})
    setManualRepairOpen({})
    setManualRepairValues({})
    setArtworkSuggestionByPath({})
    setArtworkProposalByPath({})
    setCustomArtworkPreviewByPath({})
    setArtworkRepairLoading({})
    try {
      // Refresh the Music Management catalogue and filesystem-derived paths
      // before running the metadata integrity audit. This can retire stale
      // catalogue path references when the corresponding folder contents have
      // changed, without deleting or moving any media.
      await startAndWaitForMusicCatalogScan()
      const report = await scanLibraryIntegrity()
      setIntegrityReport(report)
    } catch (err) {
      setIntegrityError(err.message || 'Library integrity scan failed.')
    } finally {
      setIntegrityLoading(false)
    }
  }

  async function handleLoadDuplicateArtists() {
    setDuplicateArtistLoading(true)
    setDuplicateArtistError('')
    setDuplicateArtistMessage('')
    try {
      const result = await fetchDuplicateArtistIdentities()
      const groups = result.groups || []
      setDuplicateArtistGroups(groups)
      setDuplicateArtistCanonical(current => {
        const next = { ...current }
        for (const group of groups) {
          if (!group.artists.some(artist => String(artist.id) === String(next[group.normalizedName]))) next[group.normalizedName] = String(group.artists[0]?.id || '')
        }
        return next
      })
    } catch (err) { setDuplicateArtistError(err.message || 'Could not load duplicate artist identities.') }
    finally { setDuplicateArtistLoading(false) }
  }

  async function handleLoadDuplicateAlbums() {
    setDuplicateAlbumLoading(true)
    setDuplicateAlbumError('')
    setDuplicateAlbumMessage('')
    try {
      const result = await fetchDuplicateAlbumIdentities()
      const groups = result.groups || []
      setDuplicateAlbumGroups(groups)
      setDuplicateAlbumCanonical(current => {
        const next = { ...current }
        for (const group of groups) {
          if (!group.albums.some(album => String(album.id) === String(next[group.normalizedTitle]))) next[group.normalizedTitle] = String(group.albums[0]?.id || '')
        }
        return next
      })
    } catch (err) { setDuplicateAlbumError(err.message || 'Could not load duplicate album identities.') }
    finally { setDuplicateAlbumLoading(false) }
  }

  async function handleReconcileDuplicateAlbum(group, sourceAlbum) {
    const canonicalId = Number(duplicateAlbumCanonical[group.normalizedTitle])
    if (!canonicalId || canonicalId === Number(sourceAlbum.id)) return
    const canonical = group.albums.find(album => Number(album.id) === canonicalId)
    if (!canonical) return
    setDuplicateAlbumPending({ group, sourceAlbum, canonical })
  }

  async function confirmDuplicateAlbumMerge() {
    if (!duplicateAlbumPending) return
    const { group, sourceAlbum, canonical } = duplicateAlbumPending
    setDuplicateAlbumBusy(current => ({ ...current, [group.normalizedTitle]: true }))
    setDuplicateAlbumError('')
    setDuplicateAlbumMessage('')
    try {
      const result = await reconcileDuplicateAlbumIdentity(Number(sourceAlbum.id), Number(canonical.id))
      setDuplicateAlbumPending(null)
      await handleLoadDuplicateAlbums()
      setDuplicateAlbumMessage(result.message || 'Album identity reconciled. Files and folders were not moved.')
    } catch (err) { setDuplicateAlbumError(err.message || 'Album reconciliation failed.') }
    finally { setDuplicateAlbumBusy(current => ({ ...current, [group.normalizedTitle]: false })) }
  }

  async function handleRetryCatalogueAfterArtistMerge() {
    setDuplicateArtistScanBusy(true)
    setDuplicateArtistError('')
    try {
      await startMusicCatalogScan()
      setDuplicateArtistMessage('Catalogue scan started. It will retry previously failed files; wait for completion before checking the scan results.')
    } catch (err) { setDuplicateArtistError(err.message || 'Could not start the catalogue retry scan.') }
    finally { setDuplicateArtistScanBusy(false) }
  }
  async function handleReconcileDuplicateArtist(group, sourceArtist) {
    const canonicalId = Number(duplicateArtistCanonical[group.normalizedName])
    if (!canonicalId || canonicalId === Number(sourceArtist.id)) return
    const canonical = group.artists.find(artist => Number(artist.id) === canonicalId)
    if (!canonical) return
    const previewLines = [
      'Source: ' + sourceArtist.name + ' (#' + sourceArtist.id + ')',
      'Canonical: ' + canonical.name + ' (#' + canonical.id + ')',
      'Affected records: ' + sourceArtist.trackCount + ' tracks and ' + sourceArtist.albumCount + ' albums.',
      '',
      'Tracks:',
      ...(sourceArtist.tracks || []).slice(0, 12).map(track => '• ' + track.title + (track.album ? ' — ' + track.album : '') + ' [' + track.path + ']'),
      ...((sourceArtist.tracks || []).length > 12 ? ['… and more tracks'] : []),
      '',
      'Albums:',
      ...(sourceArtist.albums || []).slice(0, 12).map(album => '• ' + album.title + ' [' + album.path + ']'),
      ...((sourceArtist.albums || []).length > 12 ? ['… and more albums'] : []),
      '',
      'Continue with this reassignment? Conflicting MusicBrainz IDs or ordered-credit collisions are rejected without changes.'
    ]
    const warning = previewLines.join('\n')
    if (!window.confirm(warning)) return
    setDuplicateArtistBusy(current => ({ ...current, [group.normalizedName]: true }))
    setDuplicateArtistError('')
    setDuplicateArtistMessage('')
    try {
      const result = await reconcileDuplicateArtistIdentity(Number(sourceArtist.id), canonicalId)
      await handleLoadDuplicateArtists()
      setDuplicateArtistMessage(result.message || 'Artist identity reconciled.')
    } catch (err) { setDuplicateArtistError(err.message || 'Artist reconciliation failed.') }
    finally { setDuplicateArtistBusy(current => ({ ...current, [group.normalizedName]: false })) }
  }
  async function handleFindRomanisation(track) {
    setRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const suggestion = await suggestTrackRomanisation(track.path)
      setRomanisationInputByPath(current => ({ ...current, [track.path]: suggestion.title_romanized || '' }))
      setRepairMessageByPath(current => ({ ...current, [track.path]: 'Found a MusicBrainz-verified romanised title. Review it before creating a proposal.' }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not find a verified romanisation.' }))
    } finally {
      setRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleAutoRomaniseTitle(track) {
    setRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const sourceTitle = String(track.original_title || track.title || '').trim()
      const result = await autoRomaniseTitle(sourceTitle)
      setRomanisationInputByPath(current => ({ ...current, [track.path]: result.title_romanized || '' }))
      setRepairMessageByPath(current => ({ ...current, [track.path]: 'Automatic romanisation generated. Review and edit it before previewing; it is not a verified MusicBrainz credit.' }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not automatically romanise this title.' }))
    } finally {
      setRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  function handleExtractRomanisationFromTitle(track) {
    // Prefer whichever displayed title actually contains a suffix; ORIGINALTITLE
    // may contain only the source-script title while TITLE includes both forms.
    const suffix = [track.title, track.original_title]
      .map(extractRomanisedTitleSuffix)
      .find(Boolean) || ''
    if (!suffix) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: 'No spaced title separator was found. Use a hyphen with spaces around it; hyphens inside words are preserved.' }))
      return
    }
    setRomanisationInputByPath(current => ({ ...current, [track.path]: suffix }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: 'Extracted the title suffix. Review or edit it before previewing the tag change.' }))
  }

  async function handlePreviewRomanisation(track) {
    const title = String(romanisationInputByPath[track.path] || '').trim()
    if (!title) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: 'Enter a romanised title before previewing the change.' }))
      return
    }
    setRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const metadata = { title_romanized: title }
      const translation = String(translationInputByPath[track.path] || '').trim()
      if (translation) metadata.title_translated = translation
      const includeCombinedTitle = !!combinedTitleByPath[track.path]
      if (includeCombinedTitle) {
        const original = String(track.original_title || track.title || '').trim()
        if (!original) throw new Error('The original title is unavailable; cannot safely build the combined embedded title.')
        metadata.title = original + ' - ' + title
      }
      const proposal = await previewManualTrackMetadataRepair(track.path, metadata)
      if (proposal.changes?.some(change => !['title', 'title_romanized', 'title_translated', 'album'].includes(change.field))) throw new Error('The server returned unexpected metadata changes; no proposal was accepted.')
      setRepairByPath(current => ({ ...current, [track.path]: proposal }))
      setRepairMessageByPath(current => ({ ...current, [track.path]: 'Review the proposed title variants' + (includeCombinedTitle ? ', combined embedded title' : '') + ' below. The original source title remains preserved.' }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not prepare romanisation preview.' }))
    } finally {
      setRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleSuggestRepair(track) {
    setRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const proposal = await suggestTrackMetadataRepair(track.path)
      setRepairByPath(current => ({ ...current, [track.path]: proposal }))
      setRepairMessageByPath(current => ({ ...current, [track.path]: proposal.message || '' }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not create metadata proposal.' }))
    } finally {
      setRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleSuggestExistingArtwork(track) {
    setArtworkRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const suggestion = await suggestExistingTrackArtwork(track.path)
      setArtworkSuggestionByPath(current => ({ ...current, [track.path]: suggestion }))
      if (!suggestion.found || !suggestion.coverUrl) setRepairMessageByPath(current => ({ ...current, [track.path]: 'MusicBrainz did not return a cover image for this recording.' }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Artwork lookup failed.' }))
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleUseSuggestedArtwork(track) {
    const suggestion = artworkSuggestionByPath[track.path]
    if (!suggestion?.coverUrl) return
    setArtworkRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const proposal = await createExistingTrackArtworkURLProposal(track.path, suggestion.coverUrl)
      setArtworkProposalByPath(current => ({ ...current, [track.path]: proposal }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not prepare artwork replacement.' }))
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleSuggestYTMusicArtwork(track) {
    setArtworkRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const suggestion = await suggestExistingTrackYTMusicArtwork(track.path)
      setYtMusicArtworkSuggestionByPath(current => ({ ...current, [track.path]: suggestion }))
      if (!suggestion.found || !suggestion.coverUrl) setRepairMessageByPath(current => ({ ...current, [track.path]: 'YouTube Music did not return a matching cover image.' }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'YouTube Music artwork lookup failed.' }))
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleUseYTMusicSuggestedArtwork(track) {
    const suggestion = ytMusicArtworkSuggestionByPath[track.path]
    if (!suggestion?.coverUrl) return
    setArtworkRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const proposal = await createExistingTrackArtworkURLProposal(track.path, suggestion.coverUrl)
      setArtworkProposalByPath(current => ({ ...current, [track.path]: proposal }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not prepare YouTube Music artwork replacement.' }))
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleUploadExistingArtwork(track, file) {
    if (!file) return
    setArtworkRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const preview = await new Promise((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(reader.result)
        reader.onerror = () => reject(new Error('Could not preview the selected artwork.'))
        reader.readAsDataURL(file)
      })
      const uploaded = await uploadSearchArtwork(file)
      const proposal = await createExistingTrackArtworkProposal(track.path, uploaded.coverPath)
      setCustomArtworkPreviewByPath(current => ({ ...current, [track.path]: { src: preview, width: uploaded.width, height: uploaded.height } }))
      setArtworkProposalByPath(current => ({ ...current, [track.path]: proposal }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not upload artwork.' }))
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleArtworkRepairDecision(trackPath, action) {
    const proposal = artworkProposalByPath[trackPath]
    if (!proposal) return
    setArtworkRepairLoading(current => ({ ...current, [trackPath]: true }))
    setRepairMessageByPath(current => ({ ...current, [trackPath]: '' }))
    try {
      const updated = action === 'apply'
        ? await applyTrackMetadataRepair(proposal.id)
        : action === 'accept'
          ? await acceptTrackMetadataRepair(proposal.id)
          : await restoreTrackMetadataRepair(proposal.id)
      setArtworkProposalByPath(current => ({ ...current, [trackPath]: updated }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [trackPath]: err.message || 'Artwork repair action failed.' }))
    } finally {
      setArtworkRepairLoading(current => ({ ...current, [trackPath]: false }))
    }
  }

  async function handleManualRepair(track) {
    const values = manualRepairValues[track.path] || {}
    const metadata = Object.fromEntries(['title','artist','album','date','genre','track','disc'].filter(key => String(values[key] || '').trim()).map(key => [key, String(values[key]).trim()]))
    if (!Object.keys(metadata).length) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: 'Enter at least one metadata value.' }))
      return
    }
    setRepairLoading(current => ({ ...current, [track.path]: true }))
    setRepairMessageByPath(current => ({ ...current, [track.path]: '' }))
    try {
      const proposal = await previewManualTrackMetadataRepair(track.path, metadata)
      setRepairByPath(current => ({ ...current, [track.path]: proposal }))
      setManualRepairOpen(current => ({ ...current, [track.path]: false }))
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [track.path]: err.message || 'Could not create manual metadata proposal.' }))
    } finally {
      setRepairLoading(current => ({ ...current, [track.path]: false }))
    }
  }

  async function handleRepairDecision(trackPath, action) {
    const proposal = repairByPath[trackPath]
    if (!proposal) return
    setRepairLoading(current => ({ ...current, [trackPath]: true }))
    setIntegrityError('')
    try {
      const updated = action === 'apply'
        ? await applyTrackMetadataRepair(proposal.id)
        : action === 'accept'
          ? await acceptTrackMetadataRepair(proposal.id)
          : await restoreTrackMetadataRepair(proposal.id)
      setRepairByPath(current => ({ ...current, [trackPath]: updated }))
      // Keep the integrity report and its search/filter results mounted while
      // the user works through multiple tracks. The proposal status updates in
      // place, so accepting one repair does not close the repair workspace.
    } catch (err) {
      setRepairMessageByPath(current => ({ ...current, [trackPath]: err.message || 'Metadata repair action failed.' }))
    } finally {
      setRepairLoading(current => ({ ...current, [trackPath]: false }))
    }
  }

  async function handleReplayGain() {
    if (downloading) return
    if (!replayGainConfirm) {
      setReplayGainConfirm(true)
      return
    }
    setReplayGainConfirm(false)
    setReplayGainError('')
    setReplayGainMessage('')
    setRunKind('replaygain')
    setActiveTracks([])
    setProgress({})
    setOutputLines(current => [...current, 'Starting ReplayGain 2.0 analysis for this music library.'].slice(-500))
    try {
      await startReplayGain()
      setDownloading(true)
      setReplayGainMessage('ReplayGain analysis started. Progress will appear in the output panel.')
    } catch (err) {
      setReplayGainError(err.message || 'Could not start ReplayGain analysis.')
      setOutputLines(current => [...current, 'Could not start ReplayGain analysis: ' + (err.message || 'unknown error')].slice(-500))
    }
  }

  async function handleDownload(confirmPotentialMatches = false) {
    if (!selectedTracks.length || downloading) return
    if (selectedTracks.length > 100) {
      setError('Select no more than 100 tracks for one download batch.')
      return
    }
    if (!confirmPotentialMatches) { setPotentialMatches([]); setCoverDownloadOverrideRequired(false) }
    setError('')
    setMessage('')
    setArtistCreditReviewById({})
    try {
      const response = await downloadSearchedTracks(selectedTracks.map(prepareTrackForDownload), confirmPotentialMatches, allowCoverDownloads)
      setPotentialMatches([])
      setCoverDownloadOverrideRequired(false)
      setRunKind('download')
      setActiveTracks(selectedTracks)
      setProgress(Object.fromEntries(selectedTracks.map(track => [track.videoId, 'Queued'])))
      setOutputLines(current => [...current, 'Queueing ' + selectedTracks.length + ' selected track(s) for download.'].slice(-500))
      setDownloading(true)
      setMessage('Queued ' + response.selected + ' track(s) for download.' +
        (response.duplicates_removed ? ' Removed ' + response.duplicates_removed + ' duplicate selection(s).' : ''))
    } catch (err) {
      setProgress({})
      if (Array.isArray(err.potentialMatches) && err.potentialMatches.length) {
        setPotentialMatchSource('search')
        setPotentialMatches(err.potentialMatches)
        setCoverDownloadOverrideRequired(err.requiresCoverDownloadOverride === true)
        setMessage(err.requiresCoverDownloadOverride
          ? 'A possible cover of a song already in your library was found. Enable Allow Downloading All Songs, then explicitly confirm below. Nothing has been downloaded yet.'
          : 'Review the possible library matches below. Nothing has been downloaded yet.')
        return
      }
      setError(err.message || 'Could not start the download.')
      setOutputLines(current => [...current, 'Could not start download: ' + (err.message || 'unknown error')].slice(-500))
    }
  }

  async function handleLookupDirectURLMetadata() {
    const title = directURLTitleOverride.trim()
    const artist = String(directURLMetadata.artist || '').trim()
    if (!title || !artist) {
      setDirectURLLookupMessage('Enter the song title and artist first.')
      return
    }
    setDirectURLLookupBusy(true)
    setDirectURLCoverURL('')
    setDirectURLLookupMessage('Searching MusicBrainz using the manually entered title and artist…')
    try {
      const preview = await fetchSearchMetadataPreview({
        title,
        artist,
        album: directURLMetadata.album || '',
        durationMs: 0,
      })
      if (!preview.found) {
        setDirectURLLookupMessage('No matching MusicBrainz recording was found. Your manually entered values are unchanged.')
        return
      }
      const metadata = preview.metadata || {}
      const mapped = {
        ...metadata,
        track: metadata.track_number || metadata.track || '',
        disc: metadata.disc_number || metadata.disc || '',
      }
      delete mapped.track_number
      delete mapped.disc_number
      delete mapped.duration_ms
      if (metadata.title) setDirectURLTitleOverride(metadata.title)
      setDirectURLMetadata(current => ({ ...current, ...mapped }))
      if (preview.coverUrl) setDirectURLCoverURL(preview.coverUrl)
      setDirectURLLookupMessage('MusicBrainz suggestions loaded into the editable fields. Review them before downloading.')
    } catch (err) {
      setDirectURLLookupMessage(err.message || 'MusicBrainz lookup failed.')
    } finally {
      setDirectURLLookupBusy(false)
    }
  }

  async function handleLoadYouTubePlaylist() {
    if (downloading || playlistLoading || !directVideoURL.trim()) return
    setPlaylistLoading(true)
    setError('')
    setMessage('')
    setPotentialMatches([])
    setCoverDownloadOverrideRequired(false)
    try {
      const preview = await previewYouTubeMusicPlaylist(directVideoURL)
      setPlaylistPreview(preview)
      setPlaylistSelectedById(Object.fromEntries((preview.tracks || [])
        .filter(track => track.videoId && track.metadataComplete && !track.alreadyDownloaded && (!track.potentialMatch || allowCoverDownloads))
        .map(track => [track.videoId, true])))
      const available = (preview.tracks || []).filter(track => !track.alreadyDownloaded && track.metadataComplete).length
      const skipped = (preview.tracks || []).filter(track => track.alreadyDownloaded).length
      setMessage('Loaded ' + (preview.tracks || []).length + ' playlist entries. ' + available + ' are available to download; ' + skipped + ' already exist in your library.')
    } catch (err) {
      setPlaylistPreview(null)
      setPlaylistSelectedById({})
      setError(err.message || 'Could not load the YouTube Music playlist.')
    } finally {
      setPlaylistLoading(false)
    }
  }

  async function handleDownloadYouTubePlaylist(confirmPotentialMatches = false) {
    if (!playlistPreview || downloading || directURLLoading) return
    const selected = (playlistPreview.tracks || []).filter(track => playlistSelectedById[track.videoId] && track.videoId)
    if (!selected.length) {
      setError('Select at least one available playlist track.')
      return
    }
    if (selected.length > 100) {
      setError('Select no more than 100 tracks for one download batch.')
      return
    }
    setDirectURLLoading(true)
    setError('')
    if (!confirmPotentialMatches) { setPotentialMatches([]); setCoverDownloadOverrideRequired(false) }
    try {
      const response = await downloadYouTubeMusicPlaylist(directVideoURL, selected.map(track => track.videoId), confirmPotentialMatches, allowCoverDownloads)
      setPotentialMatches([])
      setCoverDownloadOverrideRequired(false)
      const skipped = Number(response.already_downloaded_skipped || 0)
      if (response.status === 'skipped' || !response.selected) {
        setMessage('Nothing new needed downloading. Skipped ' + skipped + ' track(s) already in your library.')
        return
      }
      setRunKind('playlist-download')
      setActiveTracks(selected)
      setProgress(Object.fromEntries(selected.map(track => [track.videoId, 'Queued'])))
      setOutputLines(current => [...current, 'Queueing ' + response.selected + ' selected YouTube Music playlist track(s).'].slice(-500))
      setDownloading(true)
      setMessage('Queued ' + response.selected + ' track(s) for download.' + (skipped ? ' Skipped ' + skipped + ' already-downloaded track(s).' : ''))
    } catch (err) {
      if (Array.isArray(err.potentialMatches) && err.potentialMatches.length) {
        setPotentialMatchSource('playlist')
        setPotentialMatches(err.potentialMatches)
        setCoverDownloadOverrideRequired(err.requiresCoverDownloadOverride === true)
        setMessage(err.requiresCoverDownloadOverride
          ? 'A possible cover of a song already in your library was found. Enable Allow Downloading All Songs, then explicitly confirm below. Nothing has been downloaded yet.'
          : 'Review the possible library matches below. Nothing has been downloaded yet.')
        return
      }
      setError(err.message || 'Could not start the playlist download.')
      setOutputLines(current => [...current, 'Could not start playlist download: ' + (err.message || 'unknown error')].slice(-500))
    } finally {
      setDirectURLLoading(false)
    }
  }

  async function handleDownloadFromVideoURL(confirmPotentialMatches = false) {
    if (downloading || directURLLoading) return
    setDirectURLLoading(true)
    setError('')
    setMessage('')
    if (!confirmPotentialMatches) { setPotentialMatches([]); setCoverDownloadOverrideRequired(false) }
    try {
      await downloadTrackFromURL(directVideoURL, directURLTitleOverride, directURLMetadata, directURLCoverURL, confirmPotentialMatches, allowCoverDownloads)
      setPotentialMatches([])
      setCoverDownloadOverrideRequired(false)
      setRunKind('url-download')
      setActiveTracks([])
      setProgress({})
      setOutputLines(current => [...current, 'Queued exact YouTube video URL for download.'].slice(-500))
      setDownloading(true)
      setMessage('Direct video download queued. Explo will download the exact linked video.')
    } catch (err) {
      if (Array.isArray(err.potentialMatches) && err.potentialMatches.length) {
        setPotentialMatchSource('url')
        setPotentialMatches(err.potentialMatches)
        setCoverDownloadOverrideRequired(err.requiresCoverDownloadOverride === true)
        setMessage(err.requiresCoverDownloadOverride
          ? 'A possible cover of a song already in your library was found. Enable Allow Downloading All Songs, then explicitly confirm below. Nothing has been downloaded yet.'
          : 'Review the possible library matches below. Nothing has been downloaded yet.')
        return
      }
      setError(err.message || 'Could not start the URL download.')
      setOutputLines(current => [...current, 'Could not start URL download: ' + (err.message || 'unknown error')].slice(-500))
    } finally {
      setDirectURLLoading(false)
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
              if (runKind === 'replaygain') {
                setReplayGainMessage(exitCode === 0
                  ? 'ReplayGain analysis completed. Track and album loudness tags have been written.'
                  : 'ReplayGain analysis encountered an error. Review the search output below.')
              } else if (runKind === 'url-download') {
                setMessage(exitCode === 0
                  ? 'Direct video download finished. Review the output for the final result.'
                  : 'Direct video download encountered an error. Review the output for details.')
              } else if (runKind === 'playlist-download') {
                setMessage(exitCode === 0
                  ? 'YouTube Music playlist download finished. Review each track result in the output.'
                  : 'YouTube Music playlist download encountered an error. Review the output for details.')
              } else {
                setMessage(exitCode === 0
                  ? 'Download run finished. Review each track status in the results below.'
                  : 'The download run encountered an error. Review the search output below.')
              }
              setDownloading(false)
              return
            }
            if (!data) continue
            if (data.includes('artist credit may contain mistakes')) {
              setArtistCreditReviewById(current => {
                const next = { ...current }
                for (const track of activeTracks) {
                  const matchesTrack = data.includes(track.videoId) ||
                    fieldMatches(data, 'title', track.title) && fieldMatches(data, 'artist', track.artist)
                  if (matchesTrack) next[track.videoId] = true
                }
                return next
              })
            }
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
          if (runKind === 'replaygain') {
            setReplayGainMessage('ReplayGain output stream ended. Check the output for the final result.')
          } else if (runKind === 'url-download') {
            setMessage('Direct video download progress stream ended. Review the output for the final result.')
          } else if (runKind === 'playlist-download') {
            setMessage('YouTube Music playlist download progress stream ended. Review the output for the final result.')
          } else {
            setMessage('Download progress stream ended. Review the search output for the final result.')
          }
        }
      } catch (err) {
        if (err.name !== 'AbortError') {
          setDownloading(false)
          const streamError = err.message || 'Lost the download progress stream. The download may still have completed; review the search output.'
          if (runKind === 'replaygain') setReplayGainError(streamError)
          else setError(streamError)
          setOutputLines(current => [...current, 'Download progress stream error: ' + (err.message || 'unknown error')].slice(-500))
        }
      }
    }

    followRun()
    return () => controller.abort()
  }, [downloading, activeTracks, runKind])

  useEffect(() => {
    if (outputRef.current) outputRef.current.scrollTop = outputRef.current.scrollHeight
  }, [outputLines, outputExpanded])

  function renderTrack(track, query, chosen) {
    const state = progress[track.videoId]
    const options = trackOptions[track.videoId] || {}
    const previewState = metadataPreview[track.videoId] || {}
    const preview = previewState.preview
    const dimensions = imageDimensions[track.videoId] || {}
    const ytArea = imageArea(dimensions.ytmusic)
    const mbArea = imageArea(dimensions.musicbrainz)
    const automaticCover = mbArea > ytArea ? 'musicbrainz' : 'ytmusic'
    const coverChoice = options.coverChoice || (track.coverUrl ? automaticCover : (preview?.coverUrl ? 'musicbrainz' : 'ytmusic'))
    const selectedDimensions = coverChoice === 'custom' ? options.customCoverDimensions : (coverChoice === 'musicbrainz' ? dimensions.musicbrainz : dimensions.ytmusic)
    const nonLatinTitle = hasNonLatin(track.title)
    const nonLatinArtist = hasNonLatin(track.artist)
    const renderAlternativeEditor = (kind, label, original) => {
      const suffixKey = kind + 'Suffix'
      const typeKey = kind + 'SuffixType'
      const defaultAlternativeType = kind === 'title' && track.titleRomanized ? 'romanized' : 'none'
      const selectedAlternativeType = options[typeKey] || defaultAlternativeType
      const defaultAlternative = selectedAlternativeType === 'romanized' && kind === 'title' ? track.titleRomanized : ''
      return (
        <div className="mt-3 grid gap-2 sm:grid-cols-[150px_1fr] sm:items-center">
          <label className="text-[11px] text-[#aaa]">{label}</label>
          <div className="flex flex-wrap gap-2">
            <select value={selectedAlternativeType} onChange={event => {
              const nextType = event.target.value
              const suggestion = nextType === 'romanized'
                ? (kind === 'title' ? track.titleRomanized : track.artistRomanized)
                : (nextType === 'translated' ? (kind === 'title' ? preview?.titleTranslated : preview?.artistTranslated) : '')
              updateTrackOption(track.videoId, { [typeKey]: nextType, [suffixKey]: nextType === 'none' ? '' : (suggestion || '') })
            }}
              className="rounded-lg border border-[#444] bg-[#101010] px-2 py-2 text-[11px] text-white">
              <option value="none">Keep original only</option>
              <option value="romanized">Romanisation</option>
              <option value="translated">Translation (manual entry)</option>
              <option value="manual">Manual alternative</option>
            </select>
            {selectedAlternativeType !== 'none' && (
              <input value={options[suffixKey] ?? defaultAlternative} onChange={event => updateTrackOption(track.videoId, { [suffixKey]: event.target.value })}
                maxLength={300} placeholder="Readable text after the hyphen"
                className={'min-w-[180px] flex-1 rounded-lg border border-[#444] bg-[#101010] text-white ' + (options[typeKey] === 'manual' ? 'px-2 py-1 text-[10px]' : 'px-3 py-2 text-[12px]')} />
            )}
          </div>
          <div className="sm:col-start-2 text-[10px] text-[#777]">Original retained: {original}</div>
        </div>
      )
    }
    return (
      <div key={track.videoId} className="space-y-2">
        <div className={'flex items-center gap-3 rounded-lg border p-2.5 ' + (chosen ? 'border-accent/70 bg-accent/5' : 'border-[#2a2a2a]')}>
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
          <button type="button" onClick={() => toggleTrackDetails(track)} aria-expanded={!!options.expanded}
            className="shrink-0 rounded-full border border-[#444] px-3 py-1.5 text-[10px] text-[#bbb] hover:text-white">
            {options.expanded ? 'Hide details' : 'Metadata & cover'}
          </button>
        </div>
        {options.expanded && (
          <div className="rounded-lg border border-[#333] bg-[#121212] p-3">
            <div className="text-[10px] uppercase tracking-[1.5px] text-[#888]">Provider metadata · no enrichment run</div>
            {previewState.loading && <p className="mt-2 text-[11px] text-[#999]">Checking MusicBrainz…</p>}
            {previewState.error && <p className="mt-2 text-[11px] text-[#ef8585]">{previewState.error}</p>}
            <div className="mt-2 rounded-lg bg-[#0c0c0c] p-2">
              <div className="text-[10px] font-semibold text-[#bbb]">YouTube Music result</div>
              <div className="mt-1 grid gap-x-4 gap-y-1 sm:grid-cols-2">
                {Object.entries({
                  title: track.title,
                  artist: track.artist,
                  artists: track.artists?.join(' & ') || '',
                  album: track.album || '',
                  album_id: track.albumId || '',
                  release_year: track.year || '',
                  explicit: track.isExplicit ? 'Yes' : 'No',
                  duration_ms: track.durationMs ? String(track.durationMs) : '',
                  title_romanized: track.titleRomanized || '',
                  artist_romanized: track.artistRomanized || '',
                  video_id: track.videoId,
                  result_type: track.resultType || '',
                }).filter(([, value]) => value).map(([key, value]) => (
                  <div key={key} className="flex min-w-0 gap-2 text-[10px]">
                    <span className="shrink-0 text-[#777]">{key.replaceAll('_', ' ')}</span>
                    <span className="min-w-0 break-words text-[#bbb]">{value}</span>
                  </div>
                ))}
              </div>
            </div>
            {preview && (
              <div className="mt-2">
                {preview.found ? (
                  <>
                    <div className="text-[11px] font-semibold text-[#ddd]">MusicBrainz recording found</div>
                    <div className="mt-2 grid gap-x-4 gap-y-1 sm:grid-cols-2">
                      {Object.entries(preview.metadata || {}).map(([key, value]) => (
                        <div key={key} className="flex min-w-0 gap-2 text-[10px]">
                          <span className="shrink-0 text-[#777]">{key.replaceAll('_', ' ')}</span>
                          <span className="min-w-0 break-words text-[#bbb]">{value}</span>
                        </div>
                      ))}
                    </div>
                    {preview.recordingId && <a className="mt-2 inline-block text-[10px] text-[#9fc6b0] hover:text-white" href={'https://musicbrainz.org/recording/' + preview.recordingId} target="_blank" rel="noreferrer">Open MusicBrainz recording ↗</a>}
                  </>
                ) : <p className="text-[11px] text-[#888]">No exact MusicBrainz recording match was found. YouTube Music metadata remains available.</p>}
              </div>
            )}
            {(nonLatinTitle || nonLatinArtist) && (
              <div className="mt-3 border-t border-[#2b2b2b] pt-3">
                <div className="text-[11px] font-semibold text-[#ddd]">Readable title and artist alternatives</div>
                {nonLatinTitle && renderAlternativeEditor('title', 'Track title', track.title)}
                {nonLatinArtist && renderAlternativeEditor('artist', 'Artist', track.artist)}
                <p className="mt-2 text-[10px] text-[#777]">The original script stays in the tags. The selected alternative is appended after a hyphen, for example: 最低界隈 - Saitei Kaiwai.</p>
              </div>
            )}
            <div className="mt-3 border-t border-[#2b2b2b] pt-3">
              <div className="text-[11px] font-semibold text-[#ddd]">Download title</div>
              <label className="mt-2 block text-[10px] text-[#aaa]">
                Full track title override (optional)
                <input value={options.fullTitleOverride || ''} maxLength={300}
                  onChange={event => updateTrackOption(track.videoId, { fullTitleOverride: event.target.value })}
                  placeholder={track.title + (options.titleSuffix ? ' - ' + options.titleSuffix : '')}
                  className="mt-1 w-full rounded-md border border-[#333] bg-[#090909] px-3 py-2 text-[12px] text-white outline-none focus:border-accent" />
                <span className="mt-1 block text-[10px] text-[#777]">Replaces the complete track title, including everything before and after any hyphen. Leave empty to use the proposed title.</span>
              </label>
              <label className="mt-3 block text-[10px] text-[#aaa]">
                Output filename (without extension)
                <input value={options.filenameOverride || ''}
                  onChange={event => updateTrackOption(track.videoId, { filenameOverride: event.target.value })}
                  maxLength={180} placeholder="Leave empty to use the generated filename"
                  className="mt-1 w-full rounded-md border border-[#333] bg-[#090909] px-3 py-2 text-[12px] text-white outline-none focus:border-accent" />
                <span className="mt-1 block text-[10px] text-[#777]">Changes only the saved audio filename. Explo keeps the selected audio extension and embedded track title unchanged.</span>
              </label>
            </div>
            <div className="mt-3 border-t border-[#2b2b2b] pt-3">
              <div className="text-[11px] font-semibold text-[#ddd]">Cover artwork</div>
              <div className="mt-2 flex flex-wrap items-end gap-3">
                {track.coverUrl && <div className="flex flex-col gap-1">
                  <img src={track.coverUrl} alt="YouTube Music artwork" onLoad={event => handleArtworkImageLoad(track.videoId, 'ytmusic', event)} className="h-20 w-20 rounded object-cover" />
                  <span className="text-[9px] text-[#888]">YouTube Music {dimensions.ytmusic ? dimensions.ytmusic.width + '×' + dimensions.ytmusic.height : '· dimensions loading'}</span>
                </div>}
                {preview?.coverUrl && <div className="flex flex-col gap-1">
                  <img src={preview.coverUrl} alt="MusicBrainz artwork" onLoad={event => handleArtworkImageLoad(track.videoId, 'musicbrainz', event)} className="h-20 w-20 rounded object-cover" />
                  <span className="text-[9px] text-[#888]">MusicBrainz {dimensions.musicbrainz ? dimensions.musicbrainz.width + '×' + dimensions.musicbrainz.height : '· dimensions loading'}</span>
                </div>}
                {options.customCoverPath && <div className="flex flex-col gap-1">
                  <span className="flex h-20 w-20 items-center justify-center rounded bg-[#222] text-[10px] text-[#aaa]">Custom</span>
                  <span className="max-w-[120px] truncate text-[9px] text-[#888]">{options.customCoverName || 'Uploaded artwork'}{options.customCoverDimensions ? ' · ' + options.customCoverDimensions.width + '×' + options.customCoverDimensions.height : ''}</span>
                </div>}
                <div className="min-w-[190px] flex-1">
                  <label className="block text-[10px] text-[#aaa]">Artwork source</label>
                  <select value={coverChoice} onChange={event => updateTrackOption(track.videoId, { coverChoice: event.target.value, coverManuallySelected: true })}
                    className="mt-1 w-full rounded-lg border border-[#444] bg-[#101010] px-2 py-2 text-[11px] text-white">
                    {track.coverUrl && <option value="ytmusic">YouTube Music</option>}
                    {preview?.coverUrl && <option value="musicbrainz">MusicBrainz</option>}
                    {options.customCoverPath && <option value="custom">Custom upload</option>}
                  </select>
                  <div className="mt-1 text-[10px] text-[#777]">{options.customCoverPath && coverChoice === 'custom' ? 'Custom artwork selected' : selectedDimensions ? selectedDimensions.width + '×' + selectedDimensions.height + ' pixels' : 'Image dimensions loading'}</div>
                </div>
                <label className="cursor-pointer rounded-full border border-[#444] px-3 py-2 text-[10px] text-[#bbb] hover:text-white">
                  Upload custom cover
                  <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" onChange={event => handleArtworkUpload(track, event.target.files?.[0])} />
                </label>
              </div>
              <p className="mt-2 text-[10px] text-[#777]">Largest image is selected automatically; YouTube Music wins when both images have equal dimensions. This lookup does not run metadata enrichment.</p>
            </div>
          </div>
        )}
      </div>
    )
  }

  return (
    <div className="text-white">
      <div className="w-full">
        <div className="mb-6">
          <div className="text-[11px] uppercase tracking-[3px] text-[#888]">{page === 'repair' ? 'Explo · library repair' : 'Explo · music acquisition'}</div>
        </div>

        {page === 'repair' && <div className="space-y-5">
        <section className="mb-5 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[#292929] bg-[#171717] p-3">
          <div className="min-w-0 flex-1">
            <div className="text-[11px] font-semibold text-[#ddd]">Library loudness · ReplayGain 2.0</div>
            <p className="mt-1 text-[10px] text-[#888]">Analyse albums and write playback loudness tags. Existing tagged tracks are skipped; audio is not re-encoded.</p>
          </div>
          <button ref={replayGainButtonRef} type="button" onClick={handleReplayGain} disabled={downloading}
            className={'shrink-0 rounded-full border px-4 py-2 text-[11px] transition-colors disabled:opacity-40 ' + (replayGainConfirm ? 'border-emerald-400 bg-emerald-400 text-black font-semibold' : 'border-[#555] text-[#ddd] hover:border-accent hover:text-white')}>
            {downloading && runKind === 'replaygain' ? 'Analysing library…' : replayGainConfirm ? 'Confirm' : 'Analyse library loudness'}
          </button>
        </section>
        {runKind === 'replaygain' && replayGainError && <p role="alert" className="text-[11px] text-[#ef8585]">{replayGainError}</p>}
        {runKind === 'replaygain' && replayGainMessage && <p role="status" className="text-[11px] text-[#b8c99e]">{replayGainMessage}</p>}

        <section className="mb-5 rounded-xl border border-[#292929] bg-[#171717] p-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="min-w-0 flex-1">
              <div className="text-[11px] font-semibold text-[#ddd]">Duplicate album identities</div>
              <p className="mt-1 text-[10px] text-[#888]">Review albums with the same normalized title and album artist. Merging redirects catalogue track references only; it never moves or deletes music files. Conflicting MusicBrainz release identities are blocked.</p>
            </div>
            <button type="button" onClick={handleLoadDuplicateAlbums} disabled={duplicateAlbumLoading} className="shrink-0 rounded-full border border-[#555] px-4 py-2 text-[11px] text-[#ddd] hover:border-accent disabled:opacity-40">{duplicateAlbumLoading ? "Checking…" : "Find duplicate albums"}</button>
          </div>
          {duplicateAlbumError && <p role="alert" className="mt-2 text-[10px] text-[#ef8585]">{duplicateAlbumError}</p>}
          {duplicateAlbumMessage && <p role="status" className="mt-2 text-[10px] text-[#b8c99e]">{duplicateAlbumMessage}</p>}
          {duplicateAlbumGroups.map(group => {
            const canonicalId = String(duplicateAlbumCanonical[group.normalizedTitle] || "")
            return <div key={group.normalizedTitle} className="mt-3 rounded-lg border border-[#333] p-3">
              <div className="mb-2 flex flex-wrap items-center gap-2 text-[11px] text-white">
                <strong>{group.albums[0]?.title || group.normalizedTitle}</strong>
                <span className="text-[#777]">· {group.albums.length} catalogue identities</span>
                <label className="ml-auto flex items-center gap-2 text-[10px] text-[#aaa]">Canonical
                  <select value={canonicalId} onChange={event => setDuplicateAlbumCanonical(current => ({ ...current, [group.normalizedTitle]: event.target.value }))} className="max-w-[220px] rounded border border-[#555] bg-[#202020] px-2 py-1 text-white">
                    {group.albums.map(album => <option key={album.id} value={String(album.id)}>{album.title} · #{album.id} · {album.artist || "Unknown artist"}</option>)}
                  </select>
                </label>
              </div>
              {group.albums.map(album => <div key={album.id} className="flex flex-wrap items-center justify-between gap-2 border-t border-[#292929] py-2 text-[10px] text-[#aaa]">
                <span>{album.title} · {album.artist || "Unknown artist"} · {album.trackCount} tracks · {album.musicBrainzReleaseId || "No release ID"} · {album.path}</span>
                {String(album.id) === canonicalId ? <span className="text-[#b8c99e]">Canonical</span> : <button type="button" onClick={() => handleReconcileDuplicateAlbum(group, album)} disabled={!!duplicateAlbumBusy[group.normalizedTitle]} className="rounded-full border border-[#555] px-3 py-1 text-[10px] text-[#ddd] disabled:opacity-40">Review merge</button>}
              </div>)}
            </div>
          })}
          {duplicateAlbumPending && <div role="dialog" aria-modal="true" className="mt-3 rounded-lg border border-accent/50 bg-[#202020] p-3">
            <div className="text-[11px] font-semibold text-white">Confirm album identity merge</div>
            <p className="mt-2 text-[10px] text-[#bbb]">Merge “{duplicateAlbumPending.sourceAlbum.title}” into “{duplicateAlbumPending.canonical.title}”? {duplicateAlbumPending.sourceAlbum.trackCount} tracks will be reassigned in the catalogue. Audio files and folders will remain untouched. The operation is blocked if the album artist or MusicBrainz release identities conflict.</p>
            <div className="mt-3 flex justify-end gap-2">
              <button type="button" onClick={() => setDuplicateAlbumPending(null)} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd]">Cancel</button>
              <button type="button" onClick={confirmDuplicateAlbumMerge} disabled={!!duplicateAlbumBusy[duplicateAlbumPending.group.normalizedTitle]} className="rounded-full border border-accent px-3 py-1.5 text-[10px] text-white disabled:opacity-40">Confirm merge</button>
            </div>
          </div>}
        </section>

        <section className="mb-5 rounded-xl border border-[#292929] bg-[#171717] p-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="min-w-0 flex-1">
              <div className="text-[11px] font-semibold text-[#ddd]">Duplicate artist identities</div>
              <p className="mt-1 text-[10px] text-[#888]">Review catalogue artists with the same normalized name. Choose the canonical identity, then merge one duplicate at a time. Conflicting MusicBrainz IDs and ordered-credit collisions are blocked.</p>
            </div>
            <button type="button" onClick={handleLoadDuplicateArtists} disabled={duplicateArtistLoading} className="shrink-0 rounded-full border border-[#555] px-4 py-2 text-[11px] text-[#ddd] hover:border-accent hover:text-white disabled:opacity-40">{duplicateArtistLoading ? "Checking…" : "Find duplicate identities"}</button>
          </div>
          {duplicateArtistError && <p role="alert" className="mt-2 text-[10px] text-[#ef8585]">{duplicateArtistError}</p>}
          {duplicateArtistMessage && <p role="status" className="mt-2 text-[10px] text-[#b8c99e]">{duplicateArtistMessage}</p>}
          {duplicateArtistMessage && <button type="button" onClick={handleRetryCatalogueAfterArtistMerge} disabled={duplicateArtistScanBusy} className="mt-2 rounded-full border border-[#555] px-3 py-1 text-[10px] text-[#ddd] hover:border-accent disabled:opacity-40">{duplicateArtistScanBusy ? "Starting scan…" : "Retry catalogue scan"}</button>}
          {duplicateArtistGroups.length > 0 && <div className="mt-3 space-y-3">
            {duplicateArtistGroups.map(group => {
              const canonicalId = String(duplicateArtistCanonical[group.normalizedName] || "")
              const canonical = group.artists.find(artist => String(artist.id) === canonicalId)
              return <div key={group.normalizedName} className="rounded-lg border border-[#333] p-3">
                <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                  <div className="text-[11px] font-semibold text-white">{group.artists[0]?.name || group.normalizedName}</div>
                  <label className="flex items-center gap-2 text-[10px] text-[#aaa]">Canonical identity
                    <select value={canonicalId} onChange={event => setDuplicateArtistCanonical(current => ({ ...current, [group.normalizedName]: event.target.value }))} className="max-w-[220px] rounded border border-[#555] bg-[#202020] px-2 py-1 text-white">
                      {group.artists.map(artist => <option key={artist.id} value={String(artist.id)}>{artist.name} · #{artist.id}{artist.musicBrainzId ? " · MBID" : " · no MBID"}</option>)}
                    </select>
                  </label>
                </div>
                <div className="space-y-3">{group.artists.map(artist => <div key={artist.id} className="rounded-lg bg-black/20 p-2 text-[10px] text-[#aaa]">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">{artist.name} <span className="text-[#666]">#{artist.id} · {artist.trackCount} tracks · {artist.albumCount} albums · {artist.musicBrainzId || "No MusicBrainz ID"}</span></div>
                    {String(artist.id) === canonicalId ? <span className="text-[#b8c99e]">Canonical</span> : <button type="button" onClick={() => handleReconcileDuplicateArtist(group, artist)} disabled={!!duplicateArtistBusy[group.normalizedName] || !canonical} className="rounded-full border border-[#666] px-3 py-1 text-[#ddd] hover:border-accent disabled:opacity-40">{duplicateArtistBusy[group.normalizedName] ? "Merging…" : "Merge into canonical"}</button>}
                  </div>
                  <details className="mt-2">
                    <summary className="cursor-pointer text-[#bbb] hover:text-white">Preview affected records ({artist.trackCount} tracks, {artist.albumCount} albums)</summary>
                    <div className="mt-2 grid gap-2 md:grid-cols-2">
                      <div className="rounded border border-white/10 p-2">
                        <div className="mb-1 font-semibold text-white/80">Tracks ({artist.trackCount})</div>
                        {artist.tracks?.length ? <ul className="space-y-1">{artist.tracks.map(track => <li key={track.id} className="min-w-0"><span className="text-white/85">{track.title}</span>{track.album ? <span className="text-white/45"> · {track.album}</span> : null}<div className="break-all text-[9px] text-white/35">{track.path}</div></li>)}</ul> : <p className="text-white/40">No linked tracks.</p>}
                        {artist.trackCount > (artist.tracks?.length || 0) && <p className="mt-1 text-[9px] text-amber-200/80">Showing first {artist.tracks.length} of {artist.trackCount} tracks.</p>}
                      </div>
                      <div className="rounded border border-white/10 p-2">
                        <div className="mb-1 font-semibold text-white/80">Albums ({artist.albumCount})</div>
                        {artist.albums?.length ? <ul className="space-y-1">{artist.albums.map(album => <li key={album.id}><span className="text-white/85">{album.title}</span><div className="break-all text-[9px] text-white/35">{album.path}</div></li>)}</ul> : <p className="text-white/40">No linked albums.</p>}
                        {artist.albumCount > (artist.albums?.length || 0) && <p className="mt-1 text-[9px] text-amber-200/80">Showing first {artist.albums.length} of {artist.albumCount} albums.</p>}
                      </div>
                    </div>
                  </details>
                </div>)}</div>
              </div>
            })}
          </div>}
          {duplicateArtistGroups.length === 0 && !duplicateArtistLoading && !duplicateArtistError && <p className="mt-2 text-[10px] text-[#666]">No duplicate identity results loaded.</p>}
        </section>

        <section className="mb-5 rounded-xl border border-[#292929] bg-[#171717] p-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="min-w-0 flex-1">
              <div className="text-[11px] font-semibold text-[#ddd]">Library integrity & metadata repair</div>
              <p className="mt-1 text-[10px] text-[#888]">Scan your private music folder for missing tags or artwork and duplicate candidates. Nothing is changed or deleted by a scan.</p>
            </div>
            <div className="flex flex-wrap items-center gap-3">
              <button type="button" onClick={() => handleIntegrityScan()} disabled={integrityLoading}
                className="shrink-0 rounded-full border border-[#555] px-4 py-2 text-[11px] text-[#ddd] hover:border-accent hover:text-white disabled:opacity-40">
                {integrityLoading ? 'Scanning library…' : 'Scan library integrity'}
              </button>
            </div>
          </div>
          <div className="mt-3 mb-3">
            <FolderStructureRepair />
          </div>
          <div className="mt-3 border-t border-[#333] pt-3">
            <div className="text-[11px] font-semibold text-[#ddd]">Repair existing music</div>
            <p className="mt-1 text-[10px] text-[#888]">Choose an individual track, an album folder or an artist folder. The browser displays the original filenames from your private music folder.</p>
            <div className="mt-3 flex flex-wrap gap-2" role="group" aria-label="Repair scope">
              <button type="button" onClick={() => { setRepairMode('single'); setSelectedAlbum(null); setSelectedArtist(null); setAlbumMessage('') }}
                aria-pressed={repairMode === 'single'} className={'rounded-full border px-4 py-2 text-[10px] ' + (repairMode === 'single' ? 'border-accent bg-accent text-black font-semibold' : 'border-[#555] text-[#ccc]')}>Single track</button>
              <button type="button" onClick={() => { setRepairMode('album'); setDirectManualOpen(false); setSelectedArtist(null); setAlbumMessage('') }}
                aria-pressed={repairMode === 'album'} className={'rounded-full border px-4 py-2 text-[10px] ' + (repairMode === 'album' ? 'border-accent bg-accent text-black font-semibold' : 'border-[#555] text-[#ccc]')}>Album</button>
              <button type="button" onClick={() => { setRepairMode('artist'); setSelectedAlbum(null); setDirectManualOpen(false); setArtistMessage('') }}
                aria-pressed={repairMode === 'artist'} className={'rounded-full border px-4 py-2 text-[10px] ' + (repairMode === 'artist' ? 'border-accent bg-accent text-black font-semibold' : 'border-[#555] text-[#ccc]')}>Artist</button>
              <button type="button" onClick={() => loadMetadataBrowser('')} className="rounded-full border border-[#555] px-4 py-2 text-[10px] text-[#ddd] hover:border-accent">Browse private music folder</button>
            </div>
            {browserOpen && <div className="mt-3 rounded-lg border border-[#444] bg-[#101010] p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="text-[10px] font-semibold text-[#ddd]">Private music folder</div>
                  <div className="mt-1 break-all text-[10px] text-[#888]" dir="auto">/{browserPath}</div>
                </div>
                <div className="flex gap-2">
                  <button type="button" onClick={() => loadMetadataBrowser(browserPath.includes('/') ? browserPath.slice(0, browserPath.lastIndexOf('/')) : '')} disabled={!browserPath || browserLoading} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] disabled:opacity-40">Up</button>
                  <button type="button" onClick={() => setBrowserOpen(false)} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Close</button>
                </div>
              </div>
              {browserLoading && <p className="mt-3 text-[10px] text-[#888]">Loading folder…</p>}
              {browserError && <p role="alert" className="mt-3 text-[10px] text-[#ef8585]">{browserError}</p>}
              {!browserLoading && <div className="mt-3 max-h-64 space-y-1 overflow-y-auto">
                {browserEntries.map(entry => <div key={entry.path} className="flex items-center justify-between gap-2 rounded-md px-2 py-2 hover:bg-[#202020]">
                  <button type="button" dir="auto" title={entry.name} onClick={() => entry.kind === 'directory' ? loadMetadataBrowser(entry.path) : selectBrowserTrack(entry)}
                    className="min-w-0 flex-1 break-all text-left text-[11px] text-[#ddd]">{entry.kind === 'directory' ? '📁 ' : '♫ '}{entry.name}</button>
                  {entry.kind === 'audio' && <button type="button" onClick={() => selectBrowserTrack(entry)} className="shrink-0 rounded-full border border-[#555] px-2 py-1 text-[9px] text-[#ccc]">Select track</button>}
                </div>)}
                {!browserEntries.length && !browserError && <p className="py-3 text-center text-[10px] text-[#777]">No folders or supported audio tracks in this folder.</p>}
              </div>}
              {repairMode === 'album' && <button type="button" onClick={selectBrowserAlbum} disabled={browserLoading} className="mt-3 rounded-full bg-accent px-4 py-2 text-[10px] font-semibold text-black disabled:opacity-40">Use this folder as album</button>}
              {repairMode === 'artist' && <button type="button" onClick={selectBrowserArtist} disabled={browserLoading} className="mt-3 rounded-full bg-accent px-4 py-2 text-[10px] font-semibold text-black disabled:opacity-40">Use this folder as artist</button>}
            </div>}
            {repairMode === 'single' && <>
            <div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border border-[#333] bg-[#101010] p-2">
              <div className="min-w-0 flex-1 break-all text-[10px] text-[#ccc]" dir="auto">{directTrackPath || 'No track selected yet'}</div>
              <button type="button" onClick={() => loadMetadataBrowser('')} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd]">Choose track</button>
              <button type="button" onClick={handleDirectTrackSuggest} disabled={directTrackLoading || !directTrackPath.trim()} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">{directTrackLoading ? 'Preparing…' : 'Find metadata'}</button>
              <button type="button" onClick={() => handleSuggestExistingArtwork({ path:directTrackPath.trim() })} disabled={directTrackLoading || artworkRepairLoading[directTrackPath] || !directTrackPath.trim()} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Find artwork</button>
              <button type="button" onClick={() => setDirectManualOpen(current => !current)} disabled={!directTrackPath.trim()} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Manual edit</button>
            </div>
            {directManualOpen && <div className="mt-3 grid gap-2 sm:grid-cols-3">
              {['title','artist','album','date','genre','track','disc'].map(field => <label key={field} className="text-[9px] uppercase tracking-wider text-[#888]">{field}
                <input value={directManualValues[field] || ''} onChange={event => setDirectManualValues(current => ({ ...current, [field]:event.target.value }))}
                  className="mt-1 w-full rounded border border-[#444] bg-[#101010] px-2 py-2 text-[11px] normal-case text-white" />
              </label>)}
              <div className="sm:col-span-3"><button type="button" onClick={handleDirectManualRepair} disabled={directTrackLoading}
                className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Preview manual changes</button></div>
            </div>}
            {artworkSuggestionByPath[directTrackPath]?.coverUrl && <div className="mt-3 flex items-center gap-3">
              <img src={artworkSuggestionByPath[directTrackPath].coverUrl} alt="Suggested MusicBrainz artwork" className="h-20 w-20 rounded object-cover" />
              <div className="text-[10px] text-[#bbb]">{artworkSuggestionByPath[directTrackPath].metadata?.album || 'MusicBrainz cover suggestion'}
                {!artworkProposalByPath[directTrackPath] && <button type="button" onClick={() => handleUseSuggestedArtwork({ path:directTrackPath.trim() })} disabled={!!artworkRepairLoading[directTrackPath]} className="mt-2 block rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Use MusicBrainz artwork</button>}
              </div>
            </div>}
            {customArtworkPreviewByPath[directTrackPath] && <div className="mt-3 flex items-center gap-3"><img src={customArtworkPreviewByPath[directTrackPath].src} alt="Custom artwork preview" className="h-20 w-20 rounded object-cover" /><div className="text-[10px] text-[#bbb]">Custom artwork · {customArtworkPreviewByPath[directTrackPath].width}×{customArtworkPreviewByPath[directTrackPath].height}</div></div>}
            {!artworkProposalByPath[directTrackPath] && <label className="mt-2 inline-flex cursor-pointer rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] hover:text-white">
              Upload custom artwork
              <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" disabled={!!artworkRepairLoading[directTrackPath]} onChange={event => handleUploadExistingArtwork({ path:directTrackPath.trim() },event.target.files?.[0])} />
            </label>}
            {artworkProposalByPath[directTrackPath] && <div className="mt-3 rounded-lg border border-[#333] bg-[#101010] p-3">
              <div className="text-[10px] uppercase tracking-wider text-[#999]">Artwork proposal · {artworkProposalByPath[directTrackPath].status}</div>
              <div className="mt-2 flex flex-wrap gap-2">
                {artworkProposalByPath[directTrackPath].status === 'pending' && <button type="button" onClick={() => handleArtworkRepairDecision(directTrackPath,'apply')} disabled={!!artworkRepairLoading[directTrackPath]} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Apply artwork</button>}
                {artworkProposalByPath[directTrackPath].status === 'applied' && <>
                  <button type="button" onClick={() => handleArtworkRepairDecision(directTrackPath,'accept')} disabled={!!artworkRepairLoading[directTrackPath]} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Accept artwork</button>
                  <button type="button" onClick={() => handleArtworkRepairDecision(directTrackPath,'restore')} disabled={!!artworkRepairLoading[directTrackPath]} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Restore original</button>
                </>}
                {['accepted','restored'].includes(artworkProposalByPath[directTrackPath].status) && <span className="text-[10px] text-[#999]">Decision recorded: {artworkProposalByPath[directTrackPath].status}.</span>}
              </div>
            </div>}
            {directTrackProposal && <div className="mt-3 rounded-lg border border-[#333] bg-[#101010] p-3">
              <div className="text-[10px] uppercase tracking-wider text-[#999]">Track proposal · {directTrackProposal.status}</div>
              <div className="mt-1 break-all text-[10px] text-[#888]">{directTrackProposal.path}</div>
              <div className="mt-2 space-y-1">
                {(directTrackProposal.changes || []).map(change => <div key={change.field} className="text-[10px] text-[#bbb]"><span className="text-[#888]">{change.field}:</span> {change.current || '—'} <span className="text-[#777]">→</span> <span className="text-white">{change.proposed || '—'}</span></div>)}
              </div>
              <div className="mt-3 flex flex-wrap gap-2">
                {directTrackProposal.status === 'pending' && <button type="button" onClick={() => handleDirectRepairDecision('apply')} disabled={directTrackLoading} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Apply with backup</button>}
                {directTrackProposal.status === 'applied' && <>
                  <button type="button" onClick={() => handleDirectRepairDecision('accept')} disabled={directTrackLoading} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Accept result</button>
                  <button type="button" onClick={() => handleDirectRepairDecision('restore')} disabled={directTrackLoading} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Restore original</button>
                </>}
                {['accepted','restored'].includes(directTrackProposal.status) && <span className="text-[10px] text-[#999]">Decision recorded: {directTrackProposal.status}.</span>}
              </div>
            </div>}
            </>}
            {repairMode === 'artist' && <div className="mt-3 space-y-3">
              <div className="rounded-lg border border-[#333] bg-[#101010] p-3">
                <div className="text-[10px] uppercase tracking-wider text-[#999]">Selected artist folder</div>
                <div className="mt-1 break-all text-[11px] text-white" dir="auto">{selectedArtist?.path || 'No artist folder selected'}</div>
                <div className="mt-1 text-[10px] text-[#888]">{selectedArtist?.tracks?.length || 0} audio tracks across this folder and its album subfolders</div>
                <button type="button" onClick={() => loadMetadataBrowser('')} className="mt-2 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd]">Choose artist folder</button>
              </div>
              {selectedArtist?.tracks?.length > 0 && <div className="rounded-lg border border-[#333] bg-[#101010] p-3">
                <div className="text-[11px] font-semibold text-[#ddd]">Artist artwork</div>
                <p className="mt-1 text-[10px] text-[#888]">Artist artwork is saved as artist.jpg in this folder. Navidrome checks artist.* in the artist folder before album-level artist images and external sources.</p>
                {customArtworkPreviewByPath[selectedArtist.path || '.'] && <div className="mt-3 flex items-center gap-3"><img src={customArtworkPreviewByPath[selectedArtist.path || '.'].src} alt="Artist artwork preview" className="h-24 w-24 rounded object-cover" /><div className="text-[10px] text-[#bbb]">Preview · {customArtworkPreviewByPath[selectedArtist.path || '.'].width}×{customArtworkPreviewByPath[selectedArtist.path || '.'].height}</div></div>}
                {!artworkProposalByPath[selectedArtist.path || '.'] && <label className="mt-3 inline-flex cursor-pointer rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Upload artist artwork
                  <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" disabled={!!artworkRepairLoading[selectedArtist.path || '.']} onChange={event => handleUploadArtistArtwork(event.target.files?.[0])} />
                </label>}
                {artworkProposalByPath[selectedArtist.path || '.'] && <div className="mt-3 flex flex-wrap items-center gap-2 text-[10px]">
                  <span className="text-[#999]">Artist artwork · {artworkProposalByPath[selectedArtist.path || '.'].status}</span>
                  {artworkProposalByPath[selectedArtist.path || '.'].status === 'pending' && <button type="button" onClick={() => handleArtworkRepairDecision(selectedArtist.path || '.', 'apply')} disabled={!!artworkRepairLoading[selectedArtist.path || '.']} className="rounded-full bg-accent px-3 py-1.5 font-semibold text-black">Apply</button>}
                  {artworkProposalByPath[selectedArtist.path || '.'].status === 'applied' && <>
                    <button type="button" onClick={() => handleArtworkRepairDecision(selectedArtist.path || '.', 'accept')} disabled={!!artworkRepairLoading[selectedArtist.path || '.']} className="rounded-full bg-accent px-3 py-1.5 font-semibold text-black">Accept</button>
                    <button type="button" onClick={() => handleArtworkRepairDecision(selectedArtist.path || '.', 'restore')} disabled={!!artworkRepairLoading[selectedArtist.path || '.']} className="rounded-full border border-[#777] px-3 py-1.5 text-[#ddd]">Restore original</button>
                  </>}
                  {['accepted','restored'].includes(artworkProposalByPath[selectedArtist.path || '.'].status) && <span className="text-[#999]">Decision recorded: {artworkProposalByPath[selectedArtist.path || '.'].status}.</span>}
                </div>}
              </div>}
              {artistMessage && <p role="status" className="text-[10px] text-[#b8c99e]">{artistMessage}</p>}
            </div>}
            {repairMode === 'album' && <div className="mt-3 space-y-3">
              <div className="rounded-lg border border-[#333] bg-[#101010] p-3">
                <div className="text-[10px] uppercase tracking-wider text-[#999]">Selected album folder</div>
                <div className="mt-1 break-all text-[11px] text-white" dir="auto">{selectedAlbum?.path || 'No album folder selected'}</div>
                <div className="mt-1 text-[10px] text-[#888]">{selectedAlbum?.tracks?.length || 0} audio tracks</div>
                <button type="button" onClick={() => loadMetadataBrowser('')} className="mt-2 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ddd]">Choose album folder</button>
              </div>
              {selectedAlbum?.tracks?.length > 0 && <>
                <div className="flex flex-wrap gap-2">
                  <button type="button" onClick={handleFindAlbumMetadata} disabled={albumLoading} className="rounded-full border border-[#555] px-3 py-2 text-[10px] text-[#ddd] disabled:opacity-40">{albumLoading ? 'Working…' : 'Find metadata for album'}</button>
                  <button type="button" onClick={() => setAlbumManualOpen(current => !current)} disabled={albumLoading} className="rounded-full border border-[#555] px-3 py-2 text-[10px] text-[#ddd]">Manual edit album tags</button>
                  <button type="button" onClick={handleFindAlbumArtwork} disabled={albumLoading || !!artworkRepairLoading[selectedAlbum.path || '.']} className="rounded-full border border-[#555] px-3 py-2 text-[10px] text-[#ddd]">Find album artwork</button>
                </div>
                {albumManualOpen && <div className="grid gap-2 rounded-lg border border-[#333] bg-[#101010] p-3 sm:grid-cols-2">
                  <p className="sm:col-span-2 text-[10px] text-[#888]">These album-level fields will be previewed for every track. Track titles, artists and track/disc numbers remain individual.</p>
                  {['album','album_artist','date','original_date','genre','musicbrainz_album_id','musicbrainz_release_group_id'].map(field => <label key={field} className="text-[9px] uppercase tracking-wider text-[#888]">{field.replaceAll('_',' ')}
                    <input value={albumManualValues[field] || ''} onChange={event => setAlbumManualValues(current => ({ ...current, [field]: event.target.value }))} className="mt-1 w-full rounded border border-[#444] bg-[#171717] px-2 py-2 text-[11px] normal-case text-white" />
                  </label>)}
                  <div className="sm:col-span-2"><button type="button" onClick={handlePreviewAlbumMetadata} disabled={albumLoading} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Preview album changes</button></div>
                </div>}
                {artworkSuggestionByPath[selectedAlbum.path || '.']?.coverUrl && <div className="flex flex-wrap items-center gap-3 rounded-lg border border-[#333] bg-[#101010] p-3">
                  <img src={artworkSuggestionByPath[selectedAlbum.path || '.'].coverUrl} alt="Suggested album cover" className="h-20 w-20 rounded object-cover" />
                  <div className="text-[10px] text-[#bbb]">{artworkSuggestionByPath[selectedAlbum.path || '.'].metadata?.album || 'MusicBrainz album artwork'}
                    {!artworkProposalByPath[selectedAlbum.path || '.'] && <button type="button" onClick={handleUseAlbumArtwork} className="mt-2 block rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black">Use as album cover</button>}
                  </div>
                </div>}
                <div className="flex flex-wrap items-center gap-3">
                  <label className="inline-flex cursor-pointer rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Upload album artwork
                    <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" disabled={!!artworkRepairLoading[selectedAlbum.path || '.']} onChange={event => handleUploadAlbumArtwork(event.target.files?.[0])} />
                  </label>
                  {customArtworkPreviewByPath[selectedAlbum.path || '.'] && <img src={customArtworkPreviewByPath[selectedAlbum.path || '.'].src} alt="Custom album artwork preview" className="h-16 w-16 rounded object-cover" />}
                </div>
                {artworkProposalByPath[selectedAlbum.path || '.'] && <div className="rounded-lg border border-[#333] bg-[#101010] p-3">
                  <div className="text-[10px] uppercase tracking-wider text-[#999]">Album artwork proposal · {artworkProposalByPath[selectedAlbum.path || '.'].status}</div>
                  <div className="mt-2 flex flex-wrap gap-2">
                    {artworkProposalByPath[selectedAlbum.path || '.'].status === 'pending' && <button type="button" onClick={() => handleArtworkRepairDecision(selectedAlbum.path || '.', 'apply')} disabled={!!artworkRepairLoading[selectedAlbum.path || '.']} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black">Apply album artwork</button>}
                    {artworkProposalByPath[selectedAlbum.path || '.'].status === 'applied' && <>
                      <button type="button" onClick={() => handleArtworkRepairDecision(selectedAlbum.path || '.', 'accept')} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black">Accept album artwork</button>
                      <button type="button" onClick={() => handleArtworkRepairDecision(selectedAlbum.path || '.', 'restore')} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd]">Restore original</button>
                    </>}
                    {['accepted','restored'].includes(artworkProposalByPath[selectedAlbum.path || '.'].status) && <span className="text-[10px] text-[#999]">Decision recorded: {artworkProposalByPath[selectedAlbum.path || '.'].status}.</span>}
                  </div>
                </div>}
                <div className="space-y-2">
                  {selectedAlbum.tracks.map(path => {
                    const proposal = repairByPath[path]
                    const suggestion = artworkSuggestionByPath[path]
                    const artworkProposal = artworkProposalByPath[path]
                    const busy = !!repairLoading[path]
                    const artworkBusy = !!artworkRepairLoading[path]
                    return <div key={path} className="rounded-lg border border-[#333] bg-[#101010] p-3">
                      <div className="break-all text-[10px] text-[#ddd]" dir="auto">{path.split('/').pop()}</div>
                      {repairMessageByPath[path] && <p role="status" className="mt-1 text-[10px] text-amber-200">{repairMessageByPath[path]}</p>}
                      <div className="mt-2 flex flex-wrap gap-2">
                        {!suggestion && !artworkProposal && <button type="button" onClick={() => handleSuggestExistingArtwork({ path })} disabled={artworkBusy} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] disabled:opacity-40">{artworkBusy ? 'Looking up artwork…' : 'Find track artwork'}</button>}
                        {!artworkProposal && <label className="inline-flex cursor-pointer rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Upload track artwork
                          <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" disabled={artworkBusy} onChange={event => handleUploadExistingArtwork({ path }, event.target.files?.[0])} />
                        </label>}
                      </div>
                      {suggestion?.coverUrl && <div className="mt-2 flex items-center gap-3">
                        <img src={suggestion.coverUrl} alt="Suggested track artwork" className="h-16 w-16 rounded object-cover" />
                        {!artworkProposal && <button type="button" onClick={() => handleUseSuggestedArtwork({ path })} disabled={artworkBusy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Use for this track</button>}
                      </div>}
                      {customArtworkPreviewByPath[path] && <img src={customArtworkPreviewByPath[path].src} alt="Custom track artwork preview" className="mt-2 h-16 w-16 rounded object-cover" />}
                      {artworkProposal && <div className="mt-2 flex flex-wrap items-center gap-2 text-[10px]">
                        <span className="text-[#999]">Track artwork · {artworkProposal.status}</span>
                        {artworkProposal.status === 'pending' && <button type="button" onClick={() => handleArtworkRepairDecision(path, 'apply')} disabled={artworkBusy} className="rounded-full bg-accent px-3 py-1.5 font-semibold text-black">Apply</button>}
                        {artworkProposal.status === 'applied' && <>
                          <button type="button" onClick={() => handleArtworkRepairDecision(path, 'accept')} disabled={artworkBusy} className="rounded-full bg-accent px-3 py-1.5 font-semibold text-black">Accept</button>
                          <button type="button" onClick={() => handleArtworkRepairDecision(path, 'restore')} disabled={artworkBusy} className="rounded-full border border-[#777] px-3 py-1.5 text-[#ddd]">Restore</button>
                        </>}
                      </div>}
                      {proposal && <div className="mt-2 space-y-1">
                        <div className="text-[9px] uppercase tracking-wider text-[#888]">Metadata proposal · {proposal.status}</div>
                        {(proposal.changes || []).map(change => <div key={change.field} className="text-[10px] text-[#bbb]">{change.field}: {change.current || '—'} → {change.proposed || '—'}</div>)}
                        <div className="mt-2 flex flex-wrap gap-2">
                          {proposal.status === 'pending' && <button type="button" onClick={() => handleRepairDecision(path, 'apply')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Apply with backup</button>}
                          {proposal.status === 'applied' && <>
                            <button type="button" onClick={() => handleRepairDecision(path, 'accept')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Accept</button>
                            <button type="button" onClick={() => handleRepairDecision(path, 'restore')} disabled={busy} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Restore</button>
                          </>}
                        </div>
                      </div>}
                    </div>
                  })}
                </div>
              </>}
              {albumMessage && <p role="status" className="text-[10px] text-[#b8c99e]">{albumMessage}</p>}
            </div>}
          </div>
          {integrityError && <p role="alert" className="mt-3 text-[11px] text-[#ef8585]">{integrityError}</p>}
          <LibraryIntegrityReportBoundary key={integrityLoading ? 'scanning' : integrityReport ? `report-${integrityReport.files_scanned}` : 'empty'}>
          {integrityReport && (
            <div className="mt-4 border-t border-[#333] pt-3">
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-7">
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.files_scanned}</div><div className="text-[9px] text-[#888]">Audio files scanned</div></div>
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.files_skipped || 0}</div><div className="text-[9px] text-[#888]">Other files skipped</div></div>
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.missing_metadata?.length || 0}</div><div className="text-[9px] text-[#888]">Missing metadata</div></div>
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.artist_credit_issues?.length || 0}</div><div className="text-[9px] text-[#888]">Artist credit issues</div></div>
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.missing_artwork?.length || 0}</div><div className="text-[9px] text-[#888]">Artwork issues</div></div>
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.duplicates?.length || 0}</div><div className="text-[9px] text-[#888]">Duplicate groups</div></div>
                <div className="rounded-lg bg-[#101010] p-2"><div className="text-[17px] font-semibold">{integrityReport.romanisation_needed?.length || 0}</div><div className="text-[9px] text-[#888]">Romanisation needed</div></div>
              </div>
              <div className="mt-2 grid grid-cols-6 gap-2">
                <input
                  type="search"
                  value={integrityFilter}
                  onChange={event => setIntegrityFilter(event.target.value)}
                  placeholder="Filter title, artist or album…"
                  aria-label="Filter library integrity results by title, artist or album"
                  className="col-start-6 h-5 w-full min-w-0 rounded-md border border-[#444] bg-[#101010] px-2 text-[10px] text-white placeholder:text-[#777] focus:border-accent focus:outline-none"
                />
              </div>
              {!integrityReport.missing_metadata?.length && !integrityReport.missing_artwork?.length && !integrityReport.artist_credit_issues?.length && !integrityReport.romanisation_needed?.length && !integrityReport.duplicates?.length && !integrityReport.scan_errors?.length && !integrityReport.skipped_fingerprint_groups &&
                <p className="mt-3 text-[10px] text-[#9bbf9b]">No metadata gaps, artist-credit issues, artwork issues, romanisation gaps, or duplicate candidates were detected in the scanned audio files.</p>
              }
              {!!integrityReport.romanisation_needed?.length && (
                <details open className="mt-4 rounded-lg border border-[#333] bg-[#101010]/60 p-3">
                  <summary className="cursor-pointer select-none text-[11px] font-semibold text-[#ddd]">Non-Latin titles without a romanisation tag</summary>
                  <p className="mt-2 text-[10px] leading-relaxed text-[#999]">These tracks contain non-Latin title text but no existing TITLEROMANIZED tag. This scan only identifies candidates; it does not guess readings or change metadata.</p>
                  <div className="mt-3 space-y-2">
                    {filteredRomanisationNeeded.slice(0, integrityVisible.romanisation).map(track => (
                      <div key={track.path} className="flex items-start gap-3 rounded-lg border border-[#333] bg-[#101010] p-3">
                        <ArtworkPreview path={track.path} />
                        <div className="min-w-0 flex-1">
                        <div className="text-[11px] font-medium" dir="auto">{track.original_title || track.title || 'Unknown title'}{track.artist ? ' — ' + track.artist : ''}</div>
                        <div className="mt-1 break-all text-[10px] text-[#888]">{track.path}</div>
                        <div className="mt-1 text-[10px] text-[#c5a77a]">TITLEROMANIZED tag missing</div>
                        {repairMessageByPath[track.path] && <p role="status" className="mt-2 text-[10px] text-[#aaa]">{repairMessageByPath[track.path]}</p>}
                        {!repairByPath[track.path] && <div className="mt-2 flex flex-wrap gap-2">
                          <button type="button" onClick={() => handleFindRomanisation(track)} disabled={!!repairLoading[track.path]} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] disabled:opacity-40">{repairLoading[track.path] ? 'Searching…' : 'Find verified romanisation'}</button>
                          <button type="button" onClick={() => handleAutoRomaniseTitle(track)} disabled={!!repairLoading[track.path]} className="rounded-full border border-accent/60 px-3 py-1.5 text-[10px] text-white disabled:opacity-40">{repairLoading[track.path] ? 'Romanising…' : 'Auto romanise'}</button>
                        </div>}
                        {!repairByPath[track.path] && <>
                          <div className="mt-2">
                            <button type="button" onClick={() => handleExtractRomanisationFromTitle(track)} disabled={!!repairLoading[track.path]} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] hover:border-accent hover:text-white disabled:opacity-40">Extract romanisation from title</button>
                          </div>
                          <label className="mt-2 flex items-center gap-2 text-[10px] text-[#ccc]">
                            <input type="checkbox" checked={!!combinedTitleByPath[track.path]} onChange={event => setCombinedTitleByPath(current => ({ ...current, [track.path]: event.target.checked }))} />
                            Also set embedded title to “{track.original_title || track.title || 'original title'} - {romanisationInputByPath[track.path] || 'romanisation'}”
                          </label>
                          <div className="mt-2 flex flex-wrap items-center gap-2">
                            <input type="text" value={romanisationInputByPath[track.path] || ''} onChange={event => setRomanisationInputByPath(current => ({ ...current, [track.path]: event.target.value }))} placeholder="Romanised title (manual or suggested)" aria-label="Romanised title" className="min-w-[220px] flex-1 rounded-md border border-[#444] bg-[#181818] px-2 py-1.5 text-[10px] text-white" />
                            <input type="text" value={translationInputByPath[track.path] || ''} onChange={event => setTranslationInputByPath(current => ({ ...current, [track.path]: event.target.value }))} placeholder="Translation (optional)" aria-label="Translated title" className="min-w-[220px] flex-1 rounded-md border border-[#444] bg-[#181818] px-2 py-1.5 text-[10px] text-white" />
                            <button type="button" onClick={() => handlePreviewRomanisation(track)} disabled={!!repairLoading[track.path]} className="rounded-full border border-accent/60 px-3 py-1.5 text-[10px] text-white disabled:opacity-40">Preview tag changes</button>
                          </div>
                        </>}
                        {repairByPath[track.path] && <div className="mt-3 rounded-md border border-[#444] bg-[#181818] p-2">
                          <div className="text-[10px] font-semibold text-[#ddd]">Title variant proposal</div>
                          <div className="mt-1 text-[10px] text-[#aaa]">Current: {repairByPath[track.path].current?.title_romanized || '(empty)'}</div>
                          <div className="mt-1 text-[10px] text-white">Proposed: {repairByPath[track.path].proposed?.title_romanized || '(empty)'}</div>
                          <div className="mt-2 text-[10px] text-[#aaa]">Status: {repairByPath[track.path].status}</div>
                          {repairByPath[track.path].status === 'pending' && <button type="button" onClick={() => handleRepairDecision(track.path, 'apply')} disabled={!!repairLoading[track.path]} className="mt-2 rounded-full border border-accent/60 px-3 py-1.5 text-[10px] text-white disabled:opacity-40">Apply with backup</button>}
                          {repairByPath[track.path].status === 'applied' && <div className="mt-2 flex flex-wrap gap-2">
                            <button type="button" onClick={() => handleRepairDecision(track.path, 'accept')} disabled={!!repairLoading[track.path]} className="rounded-full border border-[#658b65] px-3 py-1.5 text-[10px] text-white disabled:opacity-40">Accept</button>
                            <button type="button" onClick={() => handleRepairDecision(track.path, 'restore')} disabled={!!repairLoading[track.path]} className="rounded-full border border-[#9a6b6b] px-3 py-1.5 text-[10px] text-white disabled:opacity-40">Restore original</button>
                          </div>}
                        </div>}
                        </div>
                      </div>
                    ))}
                  </div>
                  {filteredRomanisationNeeded.length > integrityVisible.romanisation && <button type="button" onClick={() => showMoreIntegrityResults('romanisation')} className="mt-3 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Show next 100 ({filteredRomanisationNeeded.length - integrityVisible.romanisation} remaining)</button>}
                </details>
              )}
              {!!filteredMissingArtwork.length && (
                <details open className="mt-4 rounded-lg border border-[#333] bg-[#101010]/60 p-3">
                  <summary className="cursor-pointer select-none text-[11px] font-semibold text-[#ddd]">Tracks needing artwork attention</summary>
                  <div className="mt-3">
                  <div className="space-y-2">
                    {filteredMissingArtwork.slice(0, integrityVisible.artwork).map(track => {
                      const suggestion = artworkSuggestionByPath[track.path]
                      const proposal = artworkProposalByPath[track.path]
                      const busy = !!artworkRepairLoading[track.path]
                      return <div key={track.path} className="flex items-start gap-3 rounded-lg border border-[#333] bg-[#101010] p-3">
                        <ArtworkPreview path={track.path} src={suggestion?.coverUrl || ytMusicArtworkSuggestionByPath[track.path]?.coverUrl} />
                        <div className="min-w-0 flex-1">
                        <div className="text-[11px] font-medium">{track.title || 'Unknown title'}{track.artist ? ' — ' + track.artist : ''}</div>
                        <div className="mt-1 break-all text-[10px] text-[#888]">{track.path}</div>
                        <div className="mt-1 text-[10px] text-[#c5a77a]">{track.artwork_issue === 'low_resolution' ? 'Low-resolution artwork (' + track.artwork_width + '×' + track.artwork_height + ')' : track.artwork_issue === 'unreadable' ? 'Artwork dimensions could not be read' : 'No embedded or folder artwork found'}</div>
                        {repairMessageByPath[track.path] && <p role="status" className="mt-2 rounded-md border border-amber-300/20 bg-amber-300/[0.07] px-2 py-1.5 text-[10px] text-amber-100">{repairMessageByPath[track.path]}</p>}
                        {!proposal && <div className="mt-2 flex flex-wrap gap-2">
                          {!suggestion && <button type="button" onClick={() => handleSuggestExistingArtwork(track)} disabled={busy}
                            className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] disabled:opacity-40">{busy ? 'Searching…' : 'Find MusicBrainz artwork'}</button>}
                          {!ytMusicArtworkSuggestionByPath[track.path]?.coverUrl && <button type="button" onClick={() => handleSuggestYTMusicArtwork(track)} disabled={busy}
                            className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] disabled:opacity-40">{busy ? 'Searching…' : 'Find YouTube Music artwork'}</button>}
                        </div>}
                        {customArtworkPreviewByPath[track.path] && <div className="mt-3 flex items-center gap-3"><img src={customArtworkPreviewByPath[track.path].src} alt="Uploaded artwork preview" className="h-20 w-20 rounded object-cover" /><div className="text-[10px] text-[#bbb]">Custom artwork · {customArtworkPreviewByPath[track.path].width}×{customArtworkPreviewByPath[track.path].height}</div></div>}
                        {suggestion?.coverUrl && <div className="mt-3 flex flex-wrap items-center gap-3">
                          <img src={suggestion.coverUrl} alt="Suggested MusicBrainz cover" className="h-20 w-20 rounded object-cover" />
                          <div className="min-w-[150px] flex-1">
                            <div className="text-[10px] text-[#bbb]">{suggestion.metadata?.album || 'MusicBrainz cover suggestion'}</div>
                            {!proposal && (<button type="button" onClick={() => handleUseSuggestedArtwork(track)} disabled={busy}
                              className="mt-2 rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">{busy ? 'Preparing…' : 'Use MusicBrainz artwork'}</button>)}
                          </div>
                        </div>}
                        {ytMusicArtworkSuggestionByPath[track.path]?.coverUrl && <div className="mt-3 flex flex-wrap items-center gap-3">
                          <img src={ytMusicArtworkSuggestionByPath[track.path].coverUrl} alt="Suggested YouTube Music cover" className="h-20 w-20 rounded object-cover" />
                          <div className="min-w-[150px] flex-1">
                            <div className="text-[10px] text-[#bbb]">{ytMusicArtworkSuggestionByPath[track.path].metadata?.album || 'YouTube Music cover suggestion'}</div>
                            {!proposal && <button type="button" onClick={() => handleUseYTMusicSuggestedArtwork(track)} disabled={busy}
                              className="mt-2 rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">{busy ? 'Preparing…' : 'Use YouTube Music artwork'}</button>}
                          </div>
                        </div>}
                        {!proposal && <label className="mt-2 inline-flex cursor-pointer rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] hover:text-white">
                          Upload custom artwork
                          <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" disabled={busy} onChange={event => handleUploadExistingArtwork(track,event.target.files?.[0])} />
                        </label>}
                        {proposal && <div className="mt-3 border-t border-[#333] pt-2">
                          <div className="text-[10px] uppercase tracking-wider text-[#999]">Artwork proposal · {proposal.status}</div>
                          <div className="mt-2 text-[10px] text-[#bbb]">Replace {proposal.changes?.[0]?.proposed || 'cover artwork'}. The original remains recoverable until you accept.</div>
                          <div className="mt-3 flex flex-wrap gap-2">
                            {proposal.status === 'pending' && <button type="button" onClick={() => handleArtworkRepairDecision(track.path,'apply')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">{busy ? 'Applying…' : 'Apply artwork'}</button>}
                            {proposal.status === 'applied' && <>
                              <button type="button" onClick={() => handleArtworkRepairDecision(track.path,'accept')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Accept artwork</button>
                              <button type="button" onClick={() => handleArtworkRepairDecision(track.path,'restore')} disabled={busy} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Restore original</button>
                            </>}
                            {['accepted','restored'].includes(proposal.status) && <span className="text-[10px] text-[#999]">Decision recorded: {proposal.status}.</span>}
                          </div>
                        </div>}
                        </div>
                      </div>
                    })}
                  </div>
                  {filteredMissingArtwork.length > integrityVisible.artwork && <button type="button" onClick={() => showMoreIntegrityResults('artwork')} className="mt-3 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Show next 100 ({filteredMissingArtwork.length - integrityVisible.artwork} remaining)</button>}
                  </div>
                </details>
              )}
              {!!filteredArtistCreditIssues.length && (
                <details className="mt-4 rounded-lg border border-[#8b7651]/35 bg-[#17140f]/70 p-3">
                  <summary className="cursor-pointer select-none text-[11px] font-semibold text-[#e2c99a]">Artist metadata repair · {filteredArtistCreditIssues.length} track(s) flagged for credit review</summary>
                  <p className="mt-2 text-[10px] leading-relaxed text-[#aaa]">Review primary artist, album artist and secondary contributor credits independently. MusicBrainz suggestions are optional and never applied automatically. Every change must be previewed, applied with a backup, then explicitly accepted or restored.</p>
                  <div className="mt-3 space-y-2">
                    {filteredArtistCreditIssues.slice(0, integrityVisible.artist).map(track => {
                      const editor = artistRepairByPath[track.path]
                      const busy = !!editor?.loading
                      const secondaryFields = ['original_artist','artist_romanized','artist_translated','artist_alternative','artist_sort','album_artist_sort','performer','composer','conductor','lyricist','arranger','remixer','producer','engineer','writer','orchestra','ensemble','soloist','musicbrainz_artist_id','musicbrainz_album_artist_id']
                      return <div key={track.path} className="rounded-lg border border-[#3b352b] bg-[#101010] p-3">
                        <div className="flex min-w-0 items-start gap-3">
                          <ArtworkPreview path={track.path} />
                          <div className="min-w-0 flex-1">
                            <div className="text-[11px] font-medium">{track.title || 'Unknown title'}{track.artist ? ' — ' + track.artist : ''}</div>
                            {track.album_artist && <div className="mt-1 text-[10px] text-[#aaa]">Album artist: {track.album_artist}</div>}
                            <div className="mt-1 break-all text-[10px] text-[#888]">{track.path}</div>
                          </div>
                        </div>
                        {track.artist_credit_review_reason && <div className="mt-2 rounded-md border border-amber-300/20 bg-amber-300/[0.06] px-2 py-1.5 text-[10px] text-amber-100/80">{track.artist_credit_review_reason}</div>}
                        {!editor?.fields && <button type="button" onClick={() => loadArtistCreditIssue(track)} disabled={busy} className="mt-2 rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">{busy ? 'Loading credits…' : 'Inspect and edit credits'}</button>}
                        {editor?.fields && <>
                          <div className="mt-3 text-[10px] font-semibold uppercase tracking-wider text-[#cbb88f]">Primary credits</div>
                          <div className="mt-2 grid gap-3 sm:grid-cols-2">
                            <ArtistCreditComposer label="Track primary artist credit" value={editor.fields.artist || ''} onChange={value => { updateArtistRepairField(track.path, 'artist', value); updateArtistRepairField(track.path, 'artist_credit', value) }} />
                            <ArtistCreditComposer label="Album artist credit" value={editor.fields.album_artist || ''} secondary={false} onChange={value => { updateArtistRepairField(track.path, 'album_artist', value); updateArtistRepairField(track.path, 'album_artist_credit', value) }} />
                          </div>
                          <div className="mt-3 flex flex-wrap items-center gap-2">
                            <button type="button" onClick={() => researchArtistCreditIssue(track, 'artist')} disabled={editor.loading} className="rounded-full border border-violet-300/30 px-3 py-1.5 text-[10px] text-violet-100 disabled:opacity-40">Research primary artist suggestions</button>
                            <button type="button" onClick={() => researchArtistCreditIssue(track, 'album_artist')} disabled={editor.loading} className="rounded-full border border-violet-300/30 px-3 py-1.5 text-[10px] text-violet-100 disabled:opacity-40">Research album artist suggestions</button>
                          </div>
                          {editor.research && <div className="mt-3 space-y-2">
                            {['artist','album_artist'].map(field => {
                              const credit = editor.research.credits?.[field]
                              if (!credit) return null
                              return <div key={field} className="rounded-md border border-[#444] bg-[#181818] p-2">
                                <div className="text-[10px] font-semibold text-[#ddd]">{field === 'artist' ? 'Primary artist alternatives' : 'Album artist alternatives'}</div>
                                {!credit.complete && <p className="mt-1 text-[10px] text-amber-200">{credit.reason || 'MusicBrainz research is incomplete; no partial candidates are shown.'}</p>}
                                {(credit.candidates || []).map((candidate, index) => <div key={candidate.artists?.map(artist => artist.mbid).join('|') || index} className="mt-2 rounded border border-[#444] p-2">
                                  <div className="break-words text-[10px] text-white">{candidate.artists?.map(artist => artist.name + (artist.join_phrase || '')).join('')}</div>
                                  <div className="mt-1 text-[9px] text-[#888]">{candidate.evidence}</div>
                                  <button type="button" onClick={() => useArtistRepairCandidate(track.path, field, candidate)} className="mt-2 rounded-full border border-violet-300/30 px-2.5 py-1 text-[9px] text-violet-100">Use this credit</button>
                                </div>)}
                              </div>
                            })}
                          </div>}
                          <div className="mt-3 text-[10px] font-semibold uppercase tracking-wider text-[#cbb88f]">Secondary artist and contributor credits</div><p className="mt-1 text-[10px] text-[#888]">Each contributor field is independent. MusicBrainz does not alter these credits; all manual edits still require preview, backup-backed apply, and explicit accept or restore.</p>
                          <div className="mt-2 grid gap-2 sm:grid-cols-2">
                            {secondaryFields.map(field => <label key={field} className="text-[9px] uppercase tracking-wider text-[#999]">{field.replaceAll('_',' ')} · multiple names supported
                              <textarea rows={1} value={editor.fields[field] || ''} onChange={event => updateArtistRepairField(track.path, field, event.target.value)} className="mt-1 w-full resize-y rounded border border-[#444] bg-[#181818] px-2 py-2 text-[10px] normal-case text-white" />
                            </label>)}
                          </div>
                          {editor.proposal && <div className="mt-3 rounded-md border border-[#444] bg-[#181818] p-2">
                            <div className="text-[10px] font-semibold text-[#ddd]">Artist metadata proposal · {editor.proposal.status}</div>
                            <div className="mt-2 space-y-1">{(editor.proposal.changes || []).map(change => <div key={change.field} className="grid gap-1 text-[10px] sm:grid-cols-2"><span className="text-[#888]">{change.field}</span><span className="break-words text-white">{change.current || '—'} → {change.proposed || '—'}</span></div>)}</div>
                            <div className="mt-3 flex flex-wrap gap-2">
                              {editor.proposal.status === 'pending' && <button type="button" onClick={() => decideArtistCreditIssue(track, 'apply')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Apply with backup</button>}
                              {editor.proposal.status === 'applied' && <>
                                <button type="button" onClick={() => decideArtistCreditIssue(track, 'accept')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Accept changes</button>
                                <button type="button" onClick={() => decideArtistCreditIssue(track, 'restore')} disabled={busy} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Restore original</button>
                              </>}
                            </div>
                          </div>}
                          {!editor.proposal && <button type="button" onClick={() => previewArtistCreditIssue(track)} disabled={busy} className="mt-3 rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Preview artist-credit changes</button>}
                        </>}
                        {editor?.message && <p role="status" className="mt-2 text-[10px] text-[#b8c99e]">{editor.message}</p>}
                      </div>
                    })}
                  </div>
                  {filteredArtistCreditIssues.length > integrityVisible.artist && <button type="button" onClick={() => showMoreIntegrityResults('artist')} className="mt-3 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Show next 100 ({filteredArtistCreditIssues.length - integrityVisible.artist} remaining)</button>}
                </details>
              )}
              {!!filteredMissingMetadata.length && (
                <details open className="mt-4 rounded-lg border border-[#333] bg-[#101010]/60 p-3">
                  <summary className="cursor-pointer select-none text-[11px] font-semibold text-[#ddd]">Tracks needing metadata attention</summary>
                  <div className="mt-3">
                  <div className="space-y-2">
                    {filteredMissingMetadata.slice(0, integrityVisible.missing).map(track => {
                      const proposal = repairByPath[track.path]
                      const busy = !!repairLoading[track.path]
                      return <div key={track.path} className="flex items-start gap-3 rounded-lg border border-[#333] bg-[#101010] p-3">
                        <ArtworkPreview path={track.path} />
                        <div className="min-w-0 flex-1">
                        <div className="text-[11px] font-medium">{track.title || 'Unknown title'}{track.artist ? ' — ' + track.artist : ''}</div>
                        <div className="mt-1 break-all text-[10px] text-[#888]">{track.path}</div>
                        <div className="mt-1 text-[10px] text-[#c5a77a]">Missing: {track.missing_fields.join(', ')}</div>
                        {repairMessageByPath[track.path] && <p role="status" className="mt-2 rounded-md border border-amber-300/20 bg-amber-300/[0.07] px-2 py-1.5 text-[10px] text-amber-100">{repairMessageByPath[track.path]}</p>}
                        {!proposal && <div className="mt-2 flex flex-wrap gap-2">
                          <button type="button" onClick={() => handleSuggestRepair(track)} disabled={busy}
                            className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc] disabled:opacity-40">{busy ? 'Looking up metadata…' : 'Find metadata proposal'}</button>
                          <button type="button" onClick={() => {
                            setManualRepairOpen(current => ({ ...current, [track.path]: !current[track.path] }))
                            setManualRepairValues(current => ({ ...current, [track.path]: current[track.path] || { title:track.title || '', artist:track.artist || '', album:track.album || '', date:track.date || '', genre:track.genre || '', track:track.track_number || '', disc:track.disc_number || '' } }))
                          }} className="rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Enter metadata manually</button>
                        </div>}
                        {!proposal && manualRepairOpen[track.path] && <div className="mt-3 grid gap-2 sm:grid-cols-3">
                          {['title','artist','album','date','genre','track','disc'].map(field => <label key={field} className="text-[9px] uppercase tracking-wider text-[#888]">{field}
                            <input value={manualRepairValues[track.path]?.[field] || ''} onChange={event => setManualRepairValues(current => ({ ...current, [track.path]: { ...(current[track.path] || {}), [field]:event.target.value } }))}
                              className="mt-1 w-full rounded border border-[#444] bg-[#171717] px-2 py-2 text-[11px] normal-case text-white" />
                          </label>)}
                          <div className="sm:col-span-3"><button type="button" onClick={() => handleManualRepair(track)} disabled={busy}
                            className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">{busy ? 'Preparing preview…' : 'Preview manual changes'}</button></div>
                        </div>}
                        {proposal && <div className="mt-3 border-t border-[#333] pt-2">
                          <div className="text-[10px] uppercase tracking-wider text-[#999]">Proposal · {proposal.status}</div>
                          <div className="mt-2 space-y-1">
                            {(proposal.changes || []).map(change => <div key={change.field} className="text-[10px] text-[#bbb]"><span className="text-[#888]">{change.field}:</span> {change.current || '—'} <span className="text-[#777]">→</span> <span className="text-white">{change.proposed || '—'}</span></div>)}
                          </div>
                          <div className="mt-3 flex flex-wrap gap-2">
                            {proposal.status === 'pending' && <button type="button" onClick={() => handleRepairDecision(track.path, 'apply')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">{busy ? 'Applying…' : 'Apply with backup'}</button>}
                            {proposal.status === 'applied' && <>
                              <button type="button" onClick={() => handleRepairDecision(track.path, 'accept')} disabled={busy} className="rounded-full bg-accent px-3 py-1.5 text-[10px] font-semibold text-black disabled:opacity-40">Accept result</button>
                              <button type="button" onClick={() => handleRepairDecision(track.path, 'restore')} disabled={busy} className="rounded-full border border-[#777] px-3 py-1.5 text-[10px] text-[#ddd] disabled:opacity-40">Restore original</button>
                            </>}
                            {['accepted','restored'].includes(proposal.status) && <span className="text-[10px] text-[#999]">Decision recorded: {proposal.status}.</span>}
                          </div>
                        </div>}
                        </div>
                      </div>
                    })}
                  </div>
                  {filteredMissingMetadata.length > integrityVisible.missing && <button type="button" onClick={() => showMoreIntegrityResults('missing')} className="mt-3 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Show next 100 ({filteredMissingMetadata.length - integrityVisible.missing} remaining)</button>}
                  </div>
                </details>
              )}
              {!!filteredDuplicateGroups.length && (
                <div className="mt-4">
                  <div className="mb-2 text-[11px] font-semibold text-[#ddd]">Duplicate candidates · review only</div>
                  <div className="space-y-2">
                    {filteredDuplicateGroups.slice(0, integrityVisible.duplicates).map((group,index) => <div key={index} className="rounded-lg border border-[#333] bg-[#101010] p-3">
                      <div className="text-[10px] font-semibold text-[#ddd]">{group.kind === 'exact' ? 'Exact file duplicates' : group.kind === 'fingerprint' ? 'Audio fingerprint match' : 'Possible similar recordings'} · {Math.round(group.confidence * 100)}% confidence</div>
                      <div className="mt-1 text-[9px] text-[#888]">{group.basis}</div>
                      {group.tracks.slice(0, 20).map(track => <div key={track.path} className="mt-2 flex items-start gap-2 text-[10px] text-[#bbb]"><ArtworkPreview path={track.path} /><span className="min-w-0 break-all">{track.title || 'Unknown title'} — {track.artist || 'Unknown artist'} · {Math.round(track.duration || 0)} sec · {((track.size || 0) / 1048576).toFixed(1)} MB · {track.path}</span></div>)}
                      {group.tracks.length > 20 && <div className="mt-2 text-[10px] text-[#888]">And {group.tracks.length - 20} more file(s) in this group.</div>}
                    </div>)}
                  </div>
                  {filteredDuplicateGroups.length > integrityVisible.duplicates && <button type="button" onClick={() => showMoreIntegrityResults('duplicates', 50)} className="mt-3 rounded-full border border-[#555] px-3 py-1.5 text-[10px] text-[#ccc]">Show next 50 ({filteredDuplicateGroups.length - integrityVisible.duplicates} remaining)</button>}
                </div>
              )}
              {!!integrityReport.skipped_fingerprint_groups && <div className="mt-3 text-[10px] text-[#c5a77a]">{integrityReport.skipped_fingerprint_groups} very large duplicate candidate group(s) were skipped to keep scanning resource usage bounded.</div>}
              {!!integrityReport.scan_errors?.length && <div className="mt-3 text-[10px] text-[#c5a77a]">{integrityReport.scan_errors.length} file(s) could not be inspected. First: {integrityReport.scan_errors[0]}</div>}
            </div>
          )}
          </LibraryIntegrityReportBoundary>
        </section>

        </div>}

        {page === 'find' && <div className="space-y-4">
        <div className="flex gap-2 mb-4">
          <button type="button" onClick={() => changeMode('single')} className={'rounded-full px-4 py-2 text-[12px] ' + (mode === 'single' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Single track</button>
          <button type="button" onClick={() => changeMode('multiple')} className={'rounded-full px-4 py-2 text-[12px] ' + (mode === 'multiple' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Multiple tracks</button>
          <button type="button" onClick={() => changeMode('url')} className={'rounded-full px-4 py-2 text-[12px] ' + (mode === 'url' ? 'bg-accent text-black font-semibold' : 'border border-[#333] text-[#aaa]')}>Download from URL</button>
        </div>

        {mode === 'url' ? (
          <>
          <form onSubmit={event => { event.preventDefault(); handleDownloadFromVideoURL(false) }} className="rounded-xl border border-[#292929] bg-[#171717] p-4">
            <label className="block text-[12px] text-[#aaa]">
              YouTube or YouTube Music video URL
              <input value={directVideoURL} onChange={event => { setDirectVideoURL(event.target.value); setPlaylistPreview(null); setPlaylistSelectedById({}) }} maxLength={2048} type="url" required
                placeholder="https://music.youtube.com/watch?v=…"
                className="mt-2 w-full bg-[#101010] border border-[#333] rounded-lg px-3 py-3 text-[14px] text-white outline-none focus:border-accent" />
            </label>
            <label className="mt-3 flex items-center gap-2 text-[11px] text-[#ccc]"><input type="checkbox" checked={allowCoverDownloads} onChange={event => setAllowCoverDownloads(event.target.checked)} />Allow Downloading All Songs</label>
            <div className="mt-4 border-t border-[#2b2b2b] pt-4">
              <div className="text-[11px] font-semibold text-[#ddd]">Editable download metadata</div>
              <label className="mt-3 block text-[12px] text-[#aaa]">Track title
                <input value={directURLTitleOverride} onChange={event => setDirectURLTitleOverride(event.target.value)} maxLength={300}
                  placeholder="Detected title or your preferred complete title"
                  className="mt-2 w-full bg-[#101010] border border-[#333] rounded-lg px-3 py-2.5 text-[13px] text-white" />
              </label>
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
{[
                  ['artist', 'Track artist'], ['album', 'Album'], ['album_artist', 'Album artist'],
                  ['date', 'Release date'], ['genre', 'Genre'],
                ].map(([field, label]) => (
                  <label key={field} className="block text-[11px] text-[#aaa]">{label}
                    <input value={directURLMetadata[field] || ''} onChange={event => setDirectURLMetadata(current => ({ ...current, [field]: event.target.value }))}
                      maxLength={300} className="mt-1 w-full bg-[#101010] border border-[#333] rounded-lg px-3 py-2 text-[12px] text-white" />
                  </label>
                ))}
              </div>
              <div className="mt-3 flex flex-wrap items-center gap-2">
                <button type="button" onClick={handleLookupDirectURLMetadata} disabled={directURLLookupBusy || !directURLTitleOverride.trim() || !String(directURLMetadata.artist || '').trim()}
                  className="rounded-full border border-accent/50 px-3 py-2 text-[11px] text-accent disabled:opacity-40">
                  {directURLLookupBusy ? 'Looking up…' : 'Look up metadata by title and artist'}
                </button>
                {directURLCoverURL && <span className="text-[10px] text-[#888]">MusicBrainz artwork selected</span>}
              </div>
              {directURLLookupMessage && <p role="status" className="mt-2 text-[10px] text-[#aaa]">{directURLLookupMessage}</p>}
              <details className="mt-3 rounded-lg border border-[#333] bg-[#101010] p-3" open={directURLAdvancedOpen} onToggle={event => setDirectURLAdvancedOpen(event.currentTarget.open)}>
                <summary className="cursor-pointer text-[11px] text-[#bbb]">Additional metadata and identifiers</summary>
                <div className="mt-3 grid gap-3 sm:grid-cols-2">
{[
                    ['language', 'Language'], ['track', 'Track number'], ['track_total', 'Track total'],
                    ['disc', 'Disc number'], ['disc_total', 'Disc total'], ['media', 'Media'],
                    ['release_type', 'Release type'], ['release_status', 'Release status'],
                    ['musicbrainz_track_id', 'MusicBrainz recording ID'], ['musicbrainz_album_id', 'MusicBrainz release ID'],
                    ['musicbrainz_artist_id', 'MusicBrainz artist ID'], ['musicbrainz_album_artist_id', 'MusicBrainz album artist ID'],
                    ['musicbrainz_release_group_id', 'MusicBrainz release group ID'], ['musicbrainz_release_track_id', 'MusicBrainz release-track ID'],
                    ['artist_sort', 'Artist sort'], ['album_artist_sort', 'Album artist sort'],
                    ['artist_credit', 'Artist credit'], ['album_artist_credit', 'Album artist credit'],
                    ['original_title', 'Original title'], ['title_romanized', 'Romanised title'],
                    ['title_translated', 'Translated title'], ['title_alternative', 'Alternative title'],
                    ['original_artist', 'Original artist'], ['artist_romanized', 'Romanised artist'],
                    ['artist_translated', 'Translated artist'], ['artist_alternative', 'Alternative artist'],
                    ['composer', 'Composer'], ['performer', 'Performer'], ['conductor', 'Conductor'],
                    ['lyricist', 'Lyricist'], ['arranger', 'Arranger'], ['remixer', 'Remixer'],
                    ['producer', 'Producer'], ['engineer', 'Engineer'], ['writer', 'Writer'],
                    ['orchestra', 'Orchestra'], ['ensemble', 'Ensemble'], ['soloist', 'Soloist'], ['comment', 'Comment'],
                    ['release_country', 'Release country'], ['isrc', 'ISRC'],
                  ].map(([field, label]) => (
                    <label key={field} className="block text-[10px] text-[#aaa]">{label}
                      <input value={directURLMetadata[field] || ''} onChange={event => setDirectURLMetadata(current => ({ ...current, [field]: event.target.value }))}
                        maxLength={300} className="mt-1 w-full bg-[#090909] border border-[#333] rounded-md px-2.5 py-2 text-[11px] text-white" />
                    </label>
                  ))}
                </div>
              </details>
              <p className="mt-2 text-[10px] text-[#777]">Every edited value is applied to the downloaded file. The artist and album values also determine its managed artist and album folders. Blank fields retain the detected or discovered values.</p>
            </div>
            <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
              <p className="text-[11px] text-[#777]">Use Load playlist for a YouTube Music playlist, or Download exact video for one video.</p>
              <div className="flex flex-wrap gap-2">
                <button type="button" onClick={handleLoadYouTubePlaylist} disabled={downloading || playlistLoading || !directVideoURL.trim()} className="rounded-full border border-accent/50 px-4 py-2.5 text-[11px] font-semibold text-accent disabled:opacity-40">
                  {playlistLoading ? 'Loading playlist…' : 'Load playlist'}
                </button>
                <button type="submit" disabled={downloading || directURLLoading || !directVideoURL.trim()} className="shrink-0 rounded-full bg-accent text-black font-semibold text-[12px] px-5 py-2.5 disabled:opacity-40">
                  {directURLLoading ? 'Checking video…' : downloading ? 'Downloading…' : 'Download exact video'}
                </button>
              </div>
            </div>
          </form>
          {playlistPreview && <section className="rounded-xl border border-[#292929] bg-[#171717] p-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="min-w-0">
                <div className="text-[13px] font-semibold text-white">{playlistPreview.title || 'YouTube Music playlist'}</div>
                <div className="mt-1 text-[10px] text-[#888]">{playlistPreview.tracks.length} entries · already-downloaded tracks are excluded; possible matches stay unselected until you choose them</div>
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <label className="flex items-center gap-1.5 text-[10px] text-[#ccc]"><input type="checkbox" checked={allowCoverDownloads} onChange={event => setAllowCoverDownloads(event.target.checked)} />Allow Downloading All Songs</label>
                <button type="button" onClick={() => setPlaylistSelectedById(Object.fromEntries(playlistPreview.tracks.filter(track => track.videoId && track.metadataComplete && !track.alreadyDownloaded && (!track.potentialMatch || allowCoverDownloads)).map(track => [track.videoId, true])))} className="rounded-full border border-white/15 px-3 py-1.5 text-[10px] text-white/75">Select all</button>
                <button type="button" onClick={() => setPlaylistSelectedById({})} className="rounded-full border border-white/15 px-3 py-1.5 text-[10px] text-white/75">Deselect all</button>
              </div>
            </div>
            <div className="mt-3 max-h-[440px] space-y-1 overflow-y-auto">
              {playlistPreview.tracks.map((track, index) => <label key={track.videoId || index} className="flex items-center gap-3 rounded-lg border border-white/[0.06] bg-black/15 px-3 py-2">
                <input type="checkbox" checked={!!playlistSelectedById[track.videoId]} disabled={!track.videoId || !track.metadataComplete || track.alreadyDownloaded || (track.potentialMatch && !allowCoverDownloads) || downloading || directURLLoading}
                  onChange={event => setPlaylistSelectedById(current => ({ ...current, [track.videoId]: event.target.checked }))} />
                <div className="min-w-0 flex-1">
                  <div className="truncate text-[11px] font-medium text-white">{track.title || 'Untitled playlist entry'}</div>
                  <div className="truncate text-[10px] text-white/55">{track.artist || 'Artist unavailable'}{track.album ? ' · ' + track.album : ''}</div>
                  {track.potentialMatch && <div className="truncate text-[9px] text-amber-200/80">Similar library track: {track.potentialMatchTitle}{track.potentialMatchArtist ? ' — ' + track.potentialMatchArtist : ''}</div>}
                </div>
                {progress[track.videoId]
                  ? <span className={`shrink-0 text-[9px] ${progress[track.videoId] === 'Failed' ? 'text-red-300' : ['Downloaded','Already in library'].includes(progress[track.videoId]) ? 'text-emerald-300' : progress[track.videoId] === 'Downloading' || progress[track.videoId] === 'Enriching metadata' ? 'text-sky-200' : 'text-white/55'}`}>{progress[track.videoId]}</span>
                  : track.alreadyDownloaded
                    ? <span className="shrink-0 text-[9px] text-emerald-300">Already downloaded</span>
                    : track.potentialMatch
                      ? <span className="shrink-0 text-[9px] text-amber-200">Possible match</span>
                      : !track.metadataComplete
                        ? <span className="shrink-0 text-[9px] text-amber-200">Missing metadata</span>
                        : <span className="shrink-0 text-[9px] text-white/35">{durationLabel(track.durationMs)}</span>}
              </label>)}
            </div>
            <div className="mt-3 flex flex-wrap items-center justify-between gap-3 border-t border-white/10 pt-3">
              <div className="text-[10px] text-[#999]">{playlistPreview.tracks.filter(track => playlistSelectedById[track.videoId]).length} selected · {playlistPreview.tracks.filter(track => track.alreadyDownloaded).length} already downloaded</div>
              <button type="button" onClick={() => handleDownloadYouTubePlaylist(false)} disabled={downloading || directURLLoading || playlistPreview.tracks.filter(track => playlistSelectedById[track.videoId]).length === 0 || playlistPreview.tracks.filter(track => playlistSelectedById[track.videoId]).length > 100}
                className="rounded-full bg-accent px-4 py-2.5 text-[11px] font-semibold text-black disabled:opacity-40">
                {directURLLoading ? 'Preparing download…' : 'Download selected (' + playlistPreview.tracks.filter(track => playlistSelectedById[track.videoId]).length + ')'}
              </button>
            </div>
            {playlistPreview.tracks.filter(track => playlistSelectedById[track.videoId]).length > 100 && <p className="mt-2 text-[10px] text-amber-200">The existing download pipeline accepts up to 100 tracks per batch. Deselect some tracks to continue.</p>}
          </section>}
          </>
                ) : (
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
        )}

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
        {message && (
          <div role="status" className="mt-2 flex flex-wrap items-center gap-3 text-[12px] text-[#b8c99e]">
            <span>{message}</span>
            {message === 'Search results added. Your previous selections have been kept.' && results.some(item => item.searchMode === mode) && (
              <button type="button" onClick={() => clearSearchResults(mode)}
                className="rounded-full border border-[#555] px-3 py-1 text-[11px] text-[#ddd] hover:border-accent hover:text-white">
                Clear previous results
              </button>
            )}
          </div>
        )}

        {potentialMatches.length > 0 && (
          <section role="alert" className="mt-5 rounded-xl border border-amber-400/30 bg-amber-400/[0.07] p-4">
            <div className="text-[13px] font-semibold text-amber-100">{coverDownloadOverrideRequired ? 'Possible cover of a song already in your library' : 'Possible similar tracks already in your library'}</div>
            <p className="mt-1 text-[11px] leading-relaxed text-amber-100/70">
              {coverDownloadOverrideRequired
              ? 'The selected result has the same song title as a track already in your library but a different performing artist. Enable Allow Downloading All Songs and confirm that you want to download a cover of the existing song. The original file will remain untouched.'
              : 'These matches are based on title, artist and duration metadata. They are warnings, not confirmed duplicates. Existing files will not be changed.'}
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
                      {coverDownloadOverrideRequired && <p className="mt-2 text-[11px] font-medium text-amber-100">Are you sure you want to download a cover of “{match.existingTitle}” by {match.existingArtist}? The existing original will not be modified.</p>}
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
              <button type="button" onClick={() => { setPotentialMatches([]); setCoverDownloadOverrideRequired(false); setMessage('Download cancelled. No files were changed.') }} className="rounded-full border border-white/15 px-4 py-2 text-[11px] text-white/70 hover:text-white">Cancel download</button>
              <button type="button" onClick={() => potentialMatchSource === 'url' ? handleDownloadFromVideoURL(true) : potentialMatchSource === 'playlist' ? handleDownloadYouTubePlaylist(true) : handleDownload(true)} disabled={downloading || (coverDownloadOverrideRequired && !allowCoverDownloads)} className="rounded-full bg-accent px-4 py-2 text-[11px] font-semibold text-black disabled:opacity-40">{coverDownloadOverrideRequired ? 'Download cover anyway' : 'Download anyway'}</button>
            </div>
          </section>
        )}

        {(results.length > 0 || selectedTracks.length > 0) && (
          <div className="mt-6">
            <div className="flex items-center justify-between gap-4">
              <div className="text-[13px] font-semibold">Review matches <span className="text-[#777] font-normal">· {selectedTracks.length} selected across all searches</span></div>
              <label className="flex items-center gap-2 text-[11px] text-[#ccc]"><input type="checkbox" checked={allowCoverDownloads} onChange={event => setAllowCoverDownloads(event.target.checked)} />Allow Downloading All Songs</label>
              <button type="button" onClick={() => handleDownload(false)} disabled={!selectedTracks.length || selectedTracks.length > 100 || downloading}
                className="rounded-full bg-accent text-black font-semibold text-[12px] px-5 py-2.5 disabled:opacity-40">
                {downloading ? 'Downloading…' : 'Download selected (' + selectedTracks.length + ')'}
              </button>
            </div>

            {selectedTracks.length > 100 && <p className="mt-2 text-[11px] text-[#ef8585]">The download limit is 100 tracks per batch. Remove {selectedTracks.length - 100} selection(s) to continue.</p>}

            {selectedTracks.length > 0 && (
              <div className="mt-3 rounded-xl border border-accent/30 bg-[#171717] p-3">
                <div className="mb-2 text-[11px] uppercase tracking-[1.5px] text-[#999]">Selected for download</div>
                <div className="space-y-2">
                  {selectedTracks.map(track => {
                    const options = trackOptions[track.videoId] || {}
                    const displayTitle = String(options.fullTitleOverride || '').trim() || (options.titleSuffix ? track.title + ' - ' + options.titleSuffix : track.title)
                    const displayArtist = options.artistSuffix ? track.artist + ' - ' + options.artistSuffix : track.artist
                    return (
                    <div key={track.videoId} className="flex items-center gap-3 rounded-lg bg-[#101010] px-3 py-2">
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[12px] font-medium">{displayTitle}</div>
                        <div className="truncate text-[10px] text-[#999]">{displayArtist}{track.album ? ' · ' + track.album : ''}</div>
                      </div>
                      {progress[track.videoId] && <span className="shrink-0 text-[10px] text-[#b8c99e]">{progress[track.videoId]}</span>}
                      {artistCreditReviewById[track.videoId] && <span title="MusicBrainz could not verify the full artist credit. Run a library integrity check or repair the credit manually." className="shrink-0 rounded-full border border-amber-300/25 bg-amber-300/10 px-2 py-1 text-[9px] text-amber-100">Artist credit needs review</span>}
                      <button type="button" onClick={() => {
                        removeSelectedTrack(track.videoId)
                      }} className="shrink-0 text-[11px] text-[#999] hover:text-white">Remove</button>
                    </div>
                    )
                  })}
                </div>
              </div>
            )}

            {mode === 'multiple' && (
              <div className="mt-3 flex justify-end">
                <button type="button" onClick={selectFirstMatches} disabled={!results.some(result => result.searchMode === 'multiple' && result.tracks && result.tracks.length)}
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
                    <button type="button" onClick={() => setCollapsed(current => ({ ...current, [result.query]: !current[result.query] }))}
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
        </div>}
      </div>

      {page === 'find' && outputExpanded && (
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
