import { useCallback, useEffect, useRef, useState } from 'react'
import PlaylistManagement from './PlaylistManagement'
import { fetchMusicCatalog, fetchMusicCatalogDetail, fetchMusicCatalogScan, startMusicCatalogScan, previewManualTrackMetadataRepair, getTrackMetadataRepair, applyTrackMetadataRepair, acceptTrackMetadataRepair, restoreTrackMetadataRepair, deleteMusicCatalogTrack, musicCatalogArtworkURL, metadataRepairArtworkURL, fetchNonCuratedPurgePreview, purgeNonCuratedMusic, fetchDeletedMusicHistory, curateMusicTrack, uncurateMusicTrack, researchTrackArtistCredits, fetchArtistNamePreferences, saveArtistNamePreference, deleteArtistNamePreference, fetchAlbumMetadataTargets, suggestTrackRomanisation } from '../lib/api'

const PAGE_SIZE = 50

function formatDuration(milliseconds) {
  const seconds = Math.floor((Number(milliseconds) || 0) / 1000)
  return seconds ? `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}` : '—'
}
function formatGain(value) {
  if (value === undefined || value === null || value === '') return '—'
  return `${Number(value) > 0 ? '+' : ''}${Number(value).toFixed(2)} dB`
}
function buttonClass(active) {
  return `rounded-lg border px-3 py-2 text-sm transition-colors ${active
    ? 'border-white/20 bg-white/15 text-white'
    : 'border-transparent text-white/60 hover:bg-white/5 hover:text-white'}`
}
function trackPreferenceCredits(item) {
  const credits = [...(item.artistCredits || []), ...(item.albumArtistCredits || [])]
  const byID = new Map()
  for (const credit of credits) {
    const id = String(credit.musicBrainzArtistId || '').toLowerCase()
    if (id && !byID.has(id)) byID.set(id, { ...credit, musicBrainzArtistId: id })
  }
  for (const [rawID, name] of [
    [item.musicBrainzArtistId, item.mainArtist || item.artistCredit],
    [item.musicBrainzAlbumArtistId, item.albumArtistCredit],
  ]) {
    const id = String(rawID || '').toLowerCase()
    if (id && !byID.has(id)) byID.set(id, { name: name || 'MusicBrainz artist', musicBrainzArtistId: id })
  }
  return [...byID.values()]
}

function DetailField({ label, value }) {
  if (value === undefined || value === null || value === '') return null
  return <div className="min-w-0 rounded-lg border border-white/[0.07] bg-white/[0.025] px-3 py-2">
    <div className="text-[10px] uppercase tracking-wider text-white/40">{label}</div>
    <div className="mt-1 break-words text-sm text-white/85">{String(value)}</div>
  </div>
}
function ArtworkThumb({ kind, id, size = 'h-12 w-12' }) {
  return <img src={musicCatalogArtworkURL(kind, id)} alt="" loading="lazy" onError={event => { event.currentTarget.style.visibility = 'hidden' }} className={`${size} shrink-0 rounded-lg bg-white/[0.06] object-cover`} />
}
function EmbeddedArtwork({ path, size = 'h-10 w-10' }) {
  const [failed, setFailed] = useState(!path)
  if (failed) return <span aria-label="Embedded artwork unavailable" className={`${size} flex shrink-0 items-center justify-center rounded-lg border border-white/10 bg-white/[0.04] text-[8px] text-white/40`}>No cover</span>
  return <img src={metadataRepairArtworkURL(path)} alt="Embedded cover artwork" loading="lazy" onError={() => setFailed(true)} className={`${size} shrink-0 rounded-lg bg-white/[0.06] object-cover`} />
}
function TrackRow({ track, onOpen, nested = false }) {
  return <button type="button" onClick={onOpen} className={`flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition hover:bg-white/[0.05] ${nested ? 'bg-black/10' : ''}`}>
    <span className="flex min-w-0 items-center gap-3"><ArtworkThumb kind="track" id={track.id} size="h-10 w-10" /><span className="min-w-0">
      <span className="block truncate text-sm font-medium text-white">{track.title}</span>
      <span className="mt-1 block truncate text-xs text-white/55">{track.artistCredit || track.mainArtist || 'Unknown artist'}{track.album ? ` · ${track.album}` : ''}</span>
      {track.relativePath && <span className="mt-1 block truncate text-[11px] text-white/35">{track.relativePath}</span>}
      </span></span>
    <span className="shrink-0 text-xs text-white/50">{formatDuration(track.durationMs)}</span>
  </button>
}

function MusicLibraryManagement({ enabled = true }) {
  const [view, setView] = useState('tracks')
  const [scope, setScope] = useState('all')
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const requestSequence = useRef(0)
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState({ tracks: [], albums: [], artists: [], total: 0, scan: null })
  const [loading, setLoading] = useState(false)
  const [scanLoading, setScanLoading] = useState(false)
  const [error, setError] = useState('')
  const [detailCache, setDetailCache] = useState({})
  const [detailLoading, setDetailLoading] = useState({})
  const [expanded, setExpanded] = useState({})
  const [activeDetail, setActiveDetail] = useState(null)
  const [metadataExpanded, setMetadataExpanded] = useState(false)
  const [identifierDraft, setIdentifierDraft] = useState({ track: '', artist: '' })
  const [identifierDirty, setIdentifierDirty] = useState({ track: false, artist: false })
  const [identifierProposal, setIdentifierProposal] = useState(null)
  const [identifierBusy, setIdentifierBusy] = useState(false)
  const [identifierMessage, setIdentifierMessage] = useState('')
  const [artistCreditResearch, setArtistCreditResearch] = useState(null)
  const [artistCreditResearchBusy, setArtistCreditResearchBusy] = useState(false)
  const [artistCreditResearchError, setArtistCreditResearchError] = useState('')
  const [artistCreditDraft, setArtistCreditDraft] = useState({ artist: '', album_artist: '' })
  const [artistCreditProposal, setArtistCreditProposal] = useState(null)
  const [artistCreditBusy, setArtistCreditBusy] = useState(false)
  const [artistCreditMessage, setArtistCreditMessage] = useState('')
  const [preferredArtistNames, setPreferredArtistNames] = useState({})
  const [preferredArtistNameDrafts, setPreferredArtistNameDrafts] = useState({})
  const [preferredArtistNameBusy, setPreferredArtistNameBusy] = useState({})
  const [preferredArtistNameMessage, setPreferredArtistNameMessage] = useState('')
  const [titleVariantDraft, setTitleVariantDraft] = useState({ romanized: '', translated: '' })
  const [titleVariantProposal, setTitleVariantProposal] = useState(null)
  const [titleVariantBusy, setTitleVariantBusy] = useState(false)
  const [titleVariantMessage, setTitleVariantMessage] = useState('')
  const [albumMetadataEditorOpen, setAlbumMetadataEditorOpen] = useState(false)
  const [albumMetadataBusy, setAlbumMetadataBusy] = useState(false)
  const [albumMetadataTargets, setAlbumMetadataTargets] = useState([])
  const [albumMetadataSelected, setAlbumMetadataSelected] = useState([])
  const [albumMetadataDraft, setAlbumMetadataDraft] = useState({ album: '', album_artist: '', date: '' })
  const [albumMetadataProposals, setAlbumMetadataProposals] = useState([])
  const [albumMetadataMessage, setAlbumMetadataMessage] = useState('')
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [purgeTrackRecord, setPurgeTrackRecord] = useState(false)
  const [deleteBusy, setDeleteBusy] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  const [purgeReviewOpen, setPurgeReviewOpen] = useState(false)
  const [purgeLoading, setPurgeLoading] = useState(false)
  const [purgeBusy, setPurgeBusy] = useState(false)
  const [purgeTracks, setPurgeTracks] = useState([])
  const [purgeTrackIds, setPurgeTrackIds] = useState([])
  const [purgeError, setPurgeError] = useState('')
  const [historyOpen, setHistoryOpen] = useState(false)
  const [historyLoading, setHistoryLoading] = useState(false)
  const [deletedHistory, setDeletedHistory] = useState([])
  const [curateBusy, setCurateBusy] = useState(false)
  const [curationConfirmTrackId, setCurationConfirmTrackId] = useState(null)
  const [rowCurationBusyTrackId, setRowCurationBusyTrackId] = useState(null)
  const curationConfirmButtonRef = useRef(null)
  const [outputLines, setOutputLines] = useState([])
  const [outputExpanded, setOutputExpanded] = useState(false)
  const outputRef = useRef(null)
  const scanStatusRef = useRef(null)
  const appendOutput = useCallback(message => {
    const timestamp = new Date().toLocaleTimeString()
    setOutputLines(current => [...current, timestamp + ' ' + message].slice(-500))
  }, [])

  const load = useCallback(async () => {
    if (!enabled) return
    const requestId = ++requestSequence.current
    setLoading(true)
    try {
      const result = await fetchMusicCatalog({ view, scope, search, limit: PAGE_SIZE, offset })
      if (requestId !== requestSequence.current) return
      setData(current => ({ ...current, ...result }))
      setError('')
    } catch (err) {
      if (requestId !== requestSequence.current) return
      setData(current => ({ ...current, tracks: [], albums: [], artists: [], total: 0 }))
      appendOutput('Catalogue load failed: ' + (err.message || 'unknown error'))
      setError(err.message || 'Could not load music library')
    } finally {
      if (requestId === requestSequence.current) setLoading(false)
    }
  }, [enabled, view, scope, search, offset])

  const refreshScan = useCallback(async () => {
    if (!enabled) return
    try {
      const result = await fetchMusicCatalogScan()
      setData(current => ({ ...current, scan: result.scan }))
    } catch (err) { appendOutput('Could not refresh library scan status: ' + (err.message || 'unknown error')); setError(err.message || 'Could not load scan status') }
  }, [enabled, appendOutput])

  useEffect(() => { load() }, [load])
  useEffect(() => {
    if (outputRef.current) outputRef.current.scrollTop = outputRef.current.scrollHeight
  }, [outputLines, outputExpanded])
  useEffect(() => {
    if (curationConfirmTrackId === null) return undefined
    // A confirmation is transient: any interaction outside its own button cancels it.
    const dismissOnOutsidePointer = event => {
      if (!curationConfirmButtonRef.current?.contains(event.target)) setCurationConfirmTrackId(null)
    }
    const dismissOnEscape = event => {
      if (event.key === 'Escape') setCurationConfirmTrackId(null)
    }
    document.addEventListener('pointerdown', dismissOnOutsidePointer)
    document.addEventListener('keydown', dismissOnEscape)
    return () => {
      document.removeEventListener('pointerdown', dismissOnOutsidePointer)
      document.removeEventListener('keydown', dismissOnEscape)
    }
  }, [curationConfirmTrackId])
  useEffect(() => {
    const status = data.scan?.status
    const previous = scanStatusRef.current
    if (previous && (previous === 'queued' || previous === 'running') && status !== previous) {
      if (status === 'completed') appendOutput('Library scan completed: ' + (data.scan.processedFiles || 0) + ' / ' + (data.scan.totalFiles || 0) + ' files processed.')
      else if (status === 'failed') appendOutput('Library scan failed: ' + (data.scan.error || 'unknown error'))
    }
    scanStatusRef.current = status || null
  }, [data.scan?.status, data.scan?.processedFiles, data.scan?.totalFiles, data.scan?.error, appendOutput])
  useEffect(() => {
    const nextSearch = searchInput.trim()
    if (nextSearch === search) return undefined
    const timer = window.setTimeout(() => {
      setOffset(0)
      appendOutput('Filtered ' + view + ' by "' + (nextSearch || 'all') + '".')
      setSearch(nextSearch)
    }, 250)
    return () => window.clearTimeout(timer)
  }, [searchInput, search, appendOutput, view])
  useEffect(() => {
    const status = data.scan?.status
    if (status !== 'queued' && status !== 'running') return undefined
    const timer = window.setInterval(() => { load(); refreshScan() }, 2500)
    return () => window.clearInterval(timer)
  }, [data.scan?.status, load, refreshScan])

  const getDetail = useCallback(async (kind, id) => {
    const key = `${kind}:${id}`
    if (detailCache[key]) return detailCache[key]
    if (detailLoading[key]) return null
    setDetailLoading(current => ({ ...current, [key]: true }))
    try {
      const result = await fetchMusicCatalogDetail(kind, id)
      setDetailCache(current => ({ ...current, [key]: result }))
      return result
    } catch (err) {
      appendOutput(kind + ' detail load failed: ' + (err.message || 'unknown error'))
      setError(err.message || 'Could not load music details')
      return null
    } finally {
      setDetailLoading(current => ({ ...current, [key]: false }))
    }
  }, [detailCache, detailLoading])

  const openDetail = async (kind, item) => {
    const key = `${kind}:${item.id}`
    appendOutput('Opened ' + kind + ' details: ' + (item.title || item.name || item.id) + '.')
    setMetadataExpanded(false)
    setAlbumMetadataEditorOpen(false)
    setAlbumMetadataTargets([])
    setAlbumMetadataSelected([])
    setAlbumMetadataProposals([])
    setAlbumMetadataMessage('')
    setActiveDetail({ kind, item, loading: !detailCache[key], data: detailCache[key] || null })
    const result = await getDetail(kind, item.id)
    if (result) setActiveDetail({ kind, item, loading: false, data: result })
    else setActiveDetail(current => current?.kind === kind && current?.item?.id === item.id ? { ...current, loading: false } : current)
  }
  const openAlbumMetadataEditor = async () => {
    const album = activeDetail?.data?.item
    if (!album?.id || albumMetadataBusy) return
    setAlbumMetadataBusy(true)
    setAlbumMetadataMessage('')
    setAlbumMetadataProposals([])
    try {
      const result = await fetchAlbumMetadataTargets(album.id)
      const targets = result.targets || []
      setAlbumMetadataTargets(targets)
      setAlbumMetadataSelected(targets.filter(target => Number(target.album_id) === Number(album.id)).map(target => target.track_id))
      setAlbumMetadataDraft({ album: album.title || '', album_artist: album.artistCredit || '', date: album.releaseYear ? String(album.releaseYear) : '' })
      setAlbumMetadataEditorOpen(true)
      setAlbumMetadataMessage('Matching tracks were found across both curation partitions. Tracks in this album are selected; matching tracks in the other partition are optional.')
    } catch (err) {
      setAlbumMetadataMessage(err.message || 'Could not find matching album tracks')
    } finally { setAlbumMetadataBusy(false) }
  }

  const previewAlbumMetadataPropagation = async () => {
    if (albumMetadataBusy) return
    const album = activeDetail?.data?.item
    if (!album) return
    const metadata = {}
    if (albumMetadataDraft.album.trim() !== (album.title || '')) metadata.album = albumMetadataDraft.album.trim()
    if (albumMetadataDraft.album_artist.trim() !== (album.artistCredit || '')) metadata.album_artist = albumMetadataDraft.album_artist.trim()
    if (albumMetadataDraft.date.trim() !== (album.releaseYear ? String(album.releaseYear) : '')) metadata.date = albumMetadataDraft.date.trim()
    if (!Object.keys(metadata).length) { setAlbumMetadataMessage('Change at least one album field before previewing.'); return }
    const selected = albumMetadataTargets.filter(target => albumMetadataSelected.includes(target.track_id))
    if (!selected.length) { setAlbumMetadataMessage('Select at least one track to receive the album metadata changes.'); return }
    setAlbumMetadataBusy(true)
    setAlbumMetadataProposals([])
    setAlbumMetadataMessage('Preparing a separate backup-backed preview for each selected track…')
    const proposals = []
    const failures = []
    for (const target of selected) {
      try {
        const proposal = await previewManualTrackMetadataRepair(target.relative_path, metadata)
        proposals.push({ track_id: target.track_id, title: target.title, path: target.relative_path, curated: target.curated, proposal })
      } catch (err) {
        failures.push(target.relative_path + ': ' + (err.message || 'preview failed'))
      }
    }
    setAlbumMetadataProposals(proposals)
    setAlbumMetadataMessage(proposals.length
      ? 'Prepared ' + proposals.length + ' track preview(s).' + (failures.length ? ' ' + failures.length + ' track(s) could not be previewed; review the details below.' : ' Nothing has been written yet.')
      : 'No selected track needed these changes, or every preview failed. ' + failures.join(' · '))
    setAlbumMetadataBusy(false)
  }

  const applyAlbumMetadataPropagation = async () => {
    if (albumMetadataBusy || !albumMetadataProposals.length) return
    setAlbumMetadataBusy(true)
    const updated = [...albumMetadataProposals]
    const applied = []
    try {
      for (let i = 0; i < updated.length; i++) {
        if (updated[i].proposal.status !== 'pending') continue
        const result = await applyTrackMetadataRepair(updated[i].proposal.id)
        updated[i] = { ...updated[i], proposal: result }
        applied.push(i)
        setAlbumMetadataProposals([...updated])
      }
      setAlbumMetadataMessage('All selected track tags were applied with individual backups. Accept to keep the complete set or restore them.')
    } catch (err) {
      // The apply request may have reached the server even when its response
      // was lost. Re-read every proposal before deciding what needs rollback.
      // Never assume the failed request left its file untouched.
      const rollbackIndexes = new Set(applied)
      const reconciliationFailures = []
      for (let index = 0; index < updated.length; index++) {
        const entry = updated[index]
        if (entry.proposal.status !== 'pending' && !rollbackIndexes.has(index)) continue
        try {
          const latest = await getTrackMetadataRepair(entry.proposal.id)
          updated[index] = { ...entry, proposal: latest }
          if (latest.status === 'applied') rollbackIndexes.add(index)
        } catch (reconcileErr) {
          updated[index] = { ...entry, proposal: { ...entry.proposal, status: 'unknown' }, recoveryError: reconcileErr.message || 'could not verify server-side proposal state' }
          reconciliationFailures.push(entry.path + ': ' + (reconcileErr.message || 'state unavailable'))
        }
      }
      for (const index of [...rollbackIndexes].sort((left, right) => right - left)) {
        try { updated[index] = { ...updated[index], proposal: await restoreTrackMetadataRepair(updated[index].proposal.id), recoveryError: undefined } }
        catch (restoreErr) {
          updated[index] = { ...updated[index], recoveryError: restoreErr.message || 'restore failed' }
          reconciliationFailures.push(updated[index].path + ': ' + (restoreErr.message || 'restore failed'))
        }
      }
      setAlbumMetadataProposals([...updated])
      setAlbumMetadataMessage('A track update failed. Every proposal was reconciled and applied files were restored where possible. ' + (reconciliationFailures.length ? 'Manual recovery is still required for: ' + reconciliationFailures.join(' · ') + '. ' : '') + (err.message || 'Apply failed.'))
    } finally { setAlbumMetadataBusy(false) }
  }

  const acceptAlbumMetadataPropagation = async () => {
    if (albumMetadataBusy || !albumMetadataProposals.length) return
    setAlbumMetadataBusy(true)
    const updated = [...albumMetadataProposals]
    try {
      for (let i = 0; i < updated.length; i++) {
        if (updated[i].proposal.status !== 'applied') continue
        const accepted = await acceptTrackMetadataRepair(updated[i].proposal.id)
        updated[i] = { ...updated[i], proposal: accepted }
        setAlbumMetadataProposals([...updated])
      }
    } catch (err) {
      // Acceptance also has an ambiguous-response window: the server may
      // have committed the proposal and removed its backup before the client
      // receives the response. Reconcile every state before enabling actions.
      const reconciliationFailures = []
      for (let i = 0; i < updated.length; i++) {
        try {
          updated[i] = { ...updated[i], proposal: await getTrackMetadataRepair(updated[i].proposal.id), recoveryError: undefined }
        } catch (stateErr) {
          updated[i] = { ...updated[i], proposal: { ...updated[i].proposal, status: 'unknown' }, recoveryError: stateErr.message || 'could not verify proposal state' }
          reconciliationFailures.push(updated[i].path + ': ' + (stateErr.message || 'state unavailable'))
        }
      }
      setAlbumMetadataProposals(updated)
      setAlbumMetadataMessage('Acceptance was interrupted. Server states have been reconciled; accepted tracks are kept and remaining applied tracks can still be accepted or restored. ' + (reconciliationFailures.length ? 'Manual state verification is required for: ' + reconciliationFailures.join(' · ') + '. ' : '') + (err.message || 'Accept failed.'))
      setAlbumMetadataBusy(false)
      return
    }
    try {
      setAlbumMetadataMessage('Album metadata changes accepted for all selected tracks. Refreshing the catalogue…')
      await startMusicCatalogScan()
      await load()
      await refreshScan()
      setAlbumMetadataProposals([])
      setAlbumMetadataEditorOpen(false)
    } catch (err) {
      setAlbumMetadataMessage('All selected album metadata changes were accepted, but the catalogue refresh failed. Run a catalogue scan again. ' + (err.message || 'Refresh failed.'))
    } finally { setAlbumMetadataBusy(false) }
  }

  const restoreAlbumMetadataPropagation = async () => {
    if (albumMetadataBusy || !albumMetadataProposals.length) return
    setAlbumMetadataBusy(true)
    const updated = [...albumMetadataProposals]
    const failures = []
    for (let i = updated.length - 1; i >= 0; i--) {
      if (updated[i].proposal.status !== 'applied') continue
      try { updated[i] = { ...updated[i], proposal: await restoreTrackMetadataRepair(updated[i].proposal.id) } }
      catch (err) { failures.push(updated[i].path + ': ' + (err.message || 'restore failed')) }
    }
    setAlbumMetadataProposals(updated)
    setAlbumMetadataMessage(failures.length ? 'Some original tags could not be restored: ' + failures.join(' · ') : 'Original tags restored for the selected tracks.')
    setAlbumMetadataBusy(false)
  }

  useEffect(() => {
    if (activeDetail?.kind !== 'track' || !activeDetail.data?.item) return
    const item = activeDetail.data.item
    const ids = trackPreferenceCredits(item).map(credit => credit.musicBrainzArtistId)
    if (!ids.length) {
      setPreferredArtistNames({})
      setPreferredArtistNameDrafts({})
      setPreferredArtistNameMessage('')
      return
    }
    let cancelled = false
    fetchArtistNamePreferences(ids).then(result => {
      if (cancelled) return
      const preferences = result.preferences || {}
      setPreferredArtistNames(preferences)
      setPreferredArtistNameDrafts(preferences)
      setPreferredArtistNameMessage('')
    }).catch(err => {
      if (!cancelled) setPreferredArtistNameMessage(err.message || 'Could not load preferred artist names')
    })
    return () => { cancelled = true }
  }, [activeDetail?.kind, activeDetail?.item?.id, activeDetail?.data?.item?.id])

  useEffect(() => {
    if (activeDetail?.kind !== 'track' || !activeDetail.data?.item) return
    const item = activeDetail.data.item
    setIdentifierDraft({
      track: item.musicBrainzTrackId || item.musicBrainzRecordingId || '',
      artist: item.musicBrainzArtistId || '',
    })
    setIdentifierDirty({ track: false, artist: false })
    setIdentifierProposal(null)
    setIdentifierMessage('')
    setArtistCreditResearch(null)
    setArtistCreditResearchError('')
    setArtistCreditDraft({ artist: item.artistCredit || '', album_artist: item.albumArtistCredit || '' })
    setArtistCreditProposal(null)
    setArtistCreditMessage('')
  }, [activeDetail?.kind, activeDetail?.item?.id, activeDetail?.data?.item?.id])

  useEffect(() => {
    if (activeDetail?.kind !== 'track' || !activeDetail?.data?.item) return
    const item = activeDetail.data.item
    setTitleVariantDraft({ romanized: item.titleRomanized || '', translated: item.titleTranslated || '' })
    setTitleVariantProposal(null)
    setTitleVariantMessage('')
  }, [activeDetail?.kind, activeDetail?.item?.id, activeDetail?.data?.item?.id])

  const findVerifiedRomanisation = async () => {
    const path = activeDetail?.data?.item?.relativePath
    if (!path || titleVariantBusy) return
    setTitleVariantBusy(true)
    setTitleVariantMessage('')
    try {
      const result = await suggestTrackRomanisation(path)
      setTitleVariantDraft(current => ({ ...current, romanized: result.title_romanized || '' }))
      setTitleVariantProposal(null)
      setTitleVariantMessage('Verified MusicBrainz romanisation found. Preview the change before writing it.')
    } catch (err) {
      setTitleVariantMessage(err.message || 'No verified romanisation was found. You can enter one manually below.')
    } finally { setTitleVariantBusy(false) }
  }

  const previewTitleVariantChanges = async () => {
    const path = activeDetail?.data?.item?.relativePath
    if (!path || titleVariantBusy) return
    const metadata = {}
    const item = activeDetail.data.item
    if (titleVariantDraft.romanized.trim() !== (item.titleRomanized || '')) metadata.title_romanized = titleVariantDraft.romanized.trim()
    if (titleVariantDraft.translated.trim() !== (item.titleTranslated || '')) metadata.title_translated = titleVariantDraft.translated.trim()
    if (!Object.keys(metadata).length) { setTitleVariantMessage('Enter a romanised title or translation before previewing.'); return }
    setTitleVariantBusy(true)
    setTitleVariantMessage('')
    try {
      const proposal = await previewManualTrackMetadataRepair(path, metadata)
      setTitleVariantProposal(proposal)
      setTitleVariantMessage('Review the exact tag changes. The original title remains unchanged.')
    } catch (err) { setTitleVariantMessage(err.message || 'Could not prepare title variant changes') }
    finally { setTitleVariantBusy(false) }
  }

  const applyTitleVariantChanges = async () => {
    if (!titleVariantProposal?.id || titleVariantBusy) return
    setTitleVariantBusy(true)
    try {
      const proposal = await applyTrackMetadataRepair(titleVariantProposal.id)
      setTitleVariantProposal(proposal)
      setTitleVariantMessage('Title variants written with a rollback backup. Accept to keep them or restore the original file.')
    } catch (err) { setTitleVariantMessage(err.message || 'Could not apply title variant changes') }
    finally { setTitleVariantBusy(false) }
  }

  const acceptTitleVariantChanges = async () => {
    if (!titleVariantProposal?.id || titleVariantBusy) return
    setTitleVariantBusy(true)
    try {
      const proposal = await acceptTrackMetadataRepair(titleVariantProposal.id)
      setTitleVariantProposal(proposal)
      await refreshArtistCreditDetail()
      setTitleVariantProposal(null)
      setTitleVariantMessage('Title variants accepted and the catalogue refreshed.')
    } catch (err) { setTitleVariantMessage(err.message || 'Could not accept title variant changes') }
    finally { setTitleVariantBusy(false) }
  }

  const restoreTitleVariantChanges = async () => {
    if (!titleVariantProposal?.id || titleVariantBusy) return
    setTitleVariantBusy(true)
    try {
      await restoreTrackMetadataRepair(titleVariantProposal.id)
      await refreshArtistCreditDetail()
      setTitleVariantProposal(null)
      setTitleVariantMessage('Original file restored and the catalogue refreshed.')
    } catch (err) { setTitleVariantMessage(err.message || 'Could not restore the original file') }
    finally { setTitleVariantBusy(false) }
  }

  const researchArtistCredits = async () => {
    const path = activeDetail?.data?.item?.relativePath
    if (!path || artistCreditResearchBusy) return
    setArtistCreditResearchBusy(true)
    setArtistCreditResearchError('')
    setArtistCreditResearch(null)
    setArtistCreditProposal(null)
    setArtistCreditMessage('')
    appendOutput('Researching all verified MusicBrainz artist-credit alternatives.')
    try {
      const result = await researchTrackArtistCredits(path)
      setArtistCreditResearch(result)
      setArtistCreditDraft({
        artist: result.credits?.artist?.original || activeDetail.data.item.artistCredit || '',
        album_artist: result.credits?.album_artist?.original || activeDetail.data.item.albumArtistCredit || '',
      })
      appendOutput('Artist-credit research completed. Review the independently verified primary and album-artist alternatives.')
    } catch (err) {
      setArtistCreditResearchError(err.message || 'Could not research artist credits')
      appendOutput('Artist-credit research failed: ' + (err.message || 'unknown error'))
    } finally { setArtistCreditResearchBusy(false) }
  }

  const useArtistCreditCandidate = (field, candidate) => {
    const credit = (candidate.artists || []).map(artist => artist.name + (artist.join_phrase || '')).join('')
    setArtistCreditDraft(current => ({ ...current, [field]: credit }))
    setArtistCreditProposal(null)
    setArtistCreditMessage('Selected alternative copied into the editable ' + (field === 'artist' ? 'artist' : 'album artist') + ' credit. Preview it before applying.')
  }

  const refreshArtistCreditDetail = async () => {
    const trackId = activeDetail?.item?.id
    if (!trackId) throw new Error('The edited track is no longer selected.')
    const waitForScan = async scanId => {
      const deadline = Date.now() + 10 * 60 * 1000
      while (Date.now() < deadline) {
        await new Promise(resolve => window.setTimeout(resolve, 2000))
        const statusResult = await fetchMusicCatalogScan()
        const scan = statusResult.scan
        if (!scan || Number(scan.id) !== scanId) continue
        setData(current => ({ ...current, scan }))
        if (scan.status === 'failed') throw new Error(scan.error || 'The catalogue scan failed.')
        if (scan.status === 'completed') return
      }
      throw new Error('Timed out waiting for the catalogue scan to finish.')
    }
    let started
    try {
      started = await startMusicCatalogScan()
    } catch (startError) {
      const current = await fetchMusicCatalogScan()
      if (!current.scan || (current.scan.status !== 'queued' && current.scan.status !== 'running')) throw startError
      await waitForScan(Number(current.scan.id))
      started = await startMusicCatalogScan()
    }
    const scanId = Number(started.scanId)
    if (!Number.isFinite(scanId) || scanId <= 0) throw new Error('The catalogue scan could not be started.')
    setData(current => ({ ...current, scan: { ...(current.scan || {}), id: scanId, status: 'queued' } }))
    await waitForScan(scanId)
    await load()
    const key = `track:${trackId}`
    setDetailCache(current => { const next = { ...current }; delete next[key]; return next })
    const refreshed = await fetchMusicCatalogDetail('track', trackId)
    setDetailCache(current => ({ ...current, [key]: refreshed }))
    setActiveDetail(current => current?.kind === 'track' && current?.item?.id === trackId
      ? { ...current, data: refreshed }
      : current)
    setArtistCreditDraft({ artist: refreshed.item?.artistCredit || '', album_artist: refreshed.item?.albumArtistCredit || '' })
  }

  const previewArtistCreditChanges = async () => {
    const path = activeDetail?.data?.item?.relativePath
    if (!path || artistCreditBusy) return
    const metadata = {}
    const originalArtist = artistCreditResearch?.credits?.artist?.original || activeDetail?.data?.item?.artistCredit || ''
    const originalAlbumArtist = artistCreditResearch?.credits?.album_artist?.original || activeDetail?.data?.item?.albumArtistCredit || ''
    if (artistCreditDraft.artist.trim() !== originalArtist) {
      metadata.artist = artistCreditDraft.artist.trim()
      metadata.artist_credit = artistCreditDraft.artist.trim()
    }
    if (artistCreditDraft.album_artist.trim() !== originalAlbumArtist) {
      metadata.album_artist = artistCreditDraft.album_artist.trim()
      metadata.album_artist_credit = artistCreditDraft.album_artist.trim()
    }
    if (!Object.keys(metadata).length) { setArtistCreditMessage('Select or edit an artist-credit value before requesting a preview.'); return }
    setArtistCreditBusy(true)
    setArtistCreditMessage('')
    try {
      const proposal = await previewManualTrackMetadataRepair(path, metadata)
      setArtistCreditProposal(proposal)
      setArtistCreditMessage('Review the exact tag changes. Nothing has been written yet.')
    } catch (err) {
      setArtistCreditMessage(err.message || 'Could not prepare artist-credit changes')
    } finally { setArtistCreditBusy(false) }
  }

  const applyArtistCreditChanges = async () => {
    if (!artistCreditProposal?.id || artistCreditBusy) return
    setArtistCreditBusy(true)
    try {
      const proposal = await applyTrackMetadataRepair(artistCreditProposal.id)
      setArtistCreditProposal(proposal)
      setArtistCreditMessage('Artist-credit tags have been written with a backup. Accept to keep them or restore the original file.')
    } catch (err) { setArtistCreditMessage(err.message || 'Could not apply artist-credit changes') }
    finally { setArtistCreditBusy(false) }
  }

  const acceptArtistCreditChanges = async () => {
    if (!artistCreditProposal?.id || artistCreditBusy) return
    setArtistCreditBusy(true)
    try {
      const proposal = await acceptTrackMetadataRepair(artistCreditProposal.id)
      setArtistCreditProposal(proposal)
      setArtistCreditMessage('Artist-credit changes accepted. Waiting for the catalogue scan to finish…')
      await refreshArtistCreditDetail()
      setArtistCreditProposal(null)
      setArtistCreditMessage('Artist-credit tags accepted and the catalogue refreshed.')
      appendOutput('Artist-credit tags accepted and catalogue refreshed.')
    } catch (err) { setArtistCreditMessage(err.message || 'Could not accept artist-credit changes') }
    finally { setArtistCreditBusy(false) }
  }

  const restoreArtistCreditChanges = async () => {
    if (!artistCreditProposal?.id || artistCreditBusy) return
    setArtistCreditBusy(true)
    try {
      const proposal = await restoreTrackMetadataRepair(artistCreditProposal.id)
      setArtistCreditProposal(proposal)
      setArtistCreditMessage('Original artist-credit tags restored. Waiting for the catalogue scan to finish…')
      await refreshArtistCreditDetail()
      setArtistCreditProposal(null)
      setArtistCreditMessage('Original artist-credit tags restored and the catalogue refreshed.')
    } catch (err) { setArtistCreditMessage(err.message || 'Could not restore the original artist credit') }
    finally { setArtistCreditBusy(false) }
  }

  const savePreferredArtistName = async (musicBrainzArtistId) => {
    const id = String(musicBrainzArtistId || '').toLowerCase()
    const preferredName = String(preferredArtistNameDrafts[id] || '').trim()
    if (!id || !preferredName || preferredArtistNameBusy[id]) return
    setPreferredArtistNameBusy(current => ({ ...current, [id]: true }))
    setPreferredArtistNameMessage('')
    try {
      await saveArtistNamePreference(id, preferredName)
      setPreferredArtistNames(current => ({ ...current, [id]: preferredName }))
      setPreferredArtistNameDrafts(current => ({ ...current, [id]: preferredName }))
      setPreferredArtistNameMessage('Preferred name saved. Future verified-release metadata previews will use it while preserving the MusicBrainz ID.')
    } catch (err) {
      setPreferredArtistNameMessage(err.message || 'Could not save preferred artist name')
    } finally {
      setPreferredArtistNameBusy(current => ({ ...current, [id]: false }))
    }
  }

  const clearPreferredArtistName = async (musicBrainzArtistId) => {
    const id = String(musicBrainzArtistId || '').toLowerCase()
    if (!id || preferredArtistNameBusy[id]) return
    setPreferredArtistNameBusy(current => ({ ...current, [id]: true }))
    setPreferredArtistNameMessage('')
    try {
      await deleteArtistNamePreference(id)
      setPreferredArtistNames(current => { const next = { ...current }; delete next[id]; return next })
      setPreferredArtistNameDrafts(current => { const next = { ...current }; delete next[id]; return next })
      setPreferredArtistNameMessage('Preferred name removed. Future verified releases will use the MusicBrainz artist name.')
    } catch (err) {
      setPreferredArtistNameMessage(err.message || 'Could not remove preferred artist name')
    } finally {
      setPreferredArtistNameBusy(current => ({ ...current, [id]: false }))
    }
  }

  const previewIdentifierRepair = async () => {
    if (!activeDetail?.data?.item?.relativePath) return
    setIdentifierBusy(true)
    setIdentifierMessage('')
    try {
      const metadata = {}
      if (identifierDirty.track) metadata.musicbrainz_track_id = identifierDraft.track.trim()
      if (identifierDirty.artist) metadata.musicbrainz_artist_id = identifierDraft.artist.trim()
      if (Object.keys(metadata).length === 0) {
        setIdentifierMessage('Change at least one identifier before requesting a preview.')
        return
      }
      appendOutput('Preparing MusicBrainz identifier repair for ' + (activeDetail.data.item.title || activeDetail.data.item.relativePath) + '.')
      const proposal = await previewManualTrackMetadataRepair(activeDetail.data.item.relativePath, metadata)
      setIdentifierProposal(proposal)
      appendOutput('Identifier repair preview ready for ' + (activeDetail.data.item.title || activeDetail.data.item.relativePath) + '.')
      setIdentifierMessage('Review the proposed identifier changes before applying them.')
    } catch (err) {
      appendOutput('Identifier repair preview failed: ' + (err.message || 'unknown error'))
      setIdentifierMessage(err.message || 'Could not prepare identifier repair')
    } finally { setIdentifierBusy(false) }
  }

  const applyIdentifierRepair = async () => {
    if (!identifierProposal?.id) return
    setIdentifierBusy(true)
    setIdentifierMessage('')
    try {
      appendOutput('Applying MusicBrainz identifier changes to ' + (activeDetail?.data?.item?.title || 'selected track') + '.')
      const proposal = await applyTrackMetadataRepair(identifierProposal.id)
      setIdentifierProposal(proposal)
      appendOutput('Identifier changes applied; awaiting acceptance or restore.')
      setIdentifierMessage('Identifiers written to the audio file. Accept to keep the changes, or restore to undo them.')
    } catch (err) {
      appendOutput('Applying identifier changes failed: ' + (err.message || 'unknown error'))
      setIdentifierMessage(err.message || 'Could not apply identifier repair')
    } finally { setIdentifierBusy(false) }
  }

  const acceptIdentifierRepair = async () => {
    if (!identifierProposal?.id) return
    setIdentifierBusy(true)
    setIdentifierMessage('')
    try {
      appendOutput('Accepting MusicBrainz identifier changes for ' + (activeDetail?.data?.item?.title || 'selected track') + '.')
      const proposal = await acceptTrackMetadataRepair(identifierProposal.id)
      setIdentifierProposal(proposal)
      const key = `track:${activeDetail.item.id}`
      setDetailCache(current => { const next = { ...current }; delete next[key]; return next })
      const refreshed = await fetchMusicCatalogDetail('track', activeDetail.item.id)
      setDetailCache(current => ({ ...current, [key]: refreshed }))
      setActiveDetail(current => current?.kind === 'track' && current?.item?.id === activeDetail.item.id
        ? { ...current, data: refreshed }
        : current)
      setIdentifierDraft({
        track: refreshed.item?.musicBrainzTrackId || refreshed.item?.musicBrainzRecordingId || '',
        artist: refreshed.item?.musicBrainzArtistId || '',
      })
      setIdentifierDirty({ track: false, artist: false })
      setIdentifierProposal(null)
      appendOutput('MusicBrainz identifier changes saved for ' + (refreshed.item?.title || 'selected track') + '.')
      setIdentifierMessage(proposal.status === 'accepted'
        ? 'Manual MusicBrainz identifiers saved to the audio file and catalogue.'
        : 'Identifier repair accepted.')
    } catch (err) {
      appendOutput('Accepting identifier changes failed: ' + (err.message || 'unknown error'))
      setIdentifierMessage(err.message || 'Could not accept identifier repair')
    } finally { setIdentifierBusy(false) }
  }

  const restoreIdentifierRepair = async () => {
    if (!identifierProposal?.id) return
    setIdentifierBusy(true)
    setIdentifierMessage('')
    try {
      appendOutput('Restoring original audio file for ' + (activeDetail?.data?.item?.title || 'selected track') + '.')
      const proposal = await restoreTrackMetadataRepair(identifierProposal.id)
      setIdentifierProposal(proposal)
      appendOutput('Original audio file restored.')
      setIdentifierMessage('Original audio file restored. The proposed identifiers were not kept.')
    } catch (err) {
      appendOutput('Restoring original audio file failed: ' + (err.message || 'unknown error'))
      setIdentifierMessage(err.message || 'Could not restore original audio file')
    } finally { setIdentifierBusy(false) }
  }

  const confirmTrackDeletion = async () => {
    const trackId = activeDetail?.data?.item?.id || activeDetail?.item?.id
    if (!trackId || deleteBusy) return
    setDeleteBusy(true)
    setDeleteError('')
    const deletedTitle = activeDetail?.data?.item?.title || activeDetail?.item?.title || trackId
    appendOutput('Deleting song: ' + deletedTitle + (purgeTrackRecord ? ' (including catalogue record and playlist associations).' : ' (retaining a missing catalogue record).'))
    try {
      await deleteMusicCatalogTrack(trackId, purgeTrackRecord)
      appendOutput('Song deleted successfully: ' + deletedTitle + '.')
      const key = `track:${trackId}`
      setDetailCache(current => { const next = { ...current }; delete next[key]; return next })
      setDeleteConfirmOpen(false)
      setActiveDetail(null)
      setPurgeTrackRecord(false)
      await load()
    } catch (err) {
      appendOutput('Song deletion failed for ' + deletedTitle + ': ' + (err.message || 'unknown error'))
      setDeleteError(err.message || 'Could not delete the selected song')
    } finally {
      setDeleteBusy(false)
    }
  }

  const openPurgeReview = async () => {
    setPurgeReviewOpen(true)
    setPurgeLoading(true)
    setPurgeError('')
    appendOutput('Preparing the complete non-curated purge review list.')
    try {
      const result = await fetchNonCuratedPurgePreview()
      setPurgeTracks(result.tracks || [])
      setPurgeTrackIds(result.trackIds || [])
      appendOutput('Purge review loaded: ' + (result.total || 0) + ' non-curated tracks.')
    } catch (err) {
      setPurgeError(err.message || 'Could not load the non-curated track list')
      appendOutput('Purge review failed: ' + (err.message || 'unknown error'))
    } finally { setPurgeLoading(false) }
  }

  const confirmPurgeNonCurated = async () => {
    if (!purgeTrackIds.length || purgeBusy) return
    setPurgeBusy(true)
    setPurgeError('')
    appendOutput('Permanently purging ' + purgeTrackIds.length + ' non-curated tracks.')
    try {
      const result = await purgeNonCuratedMusic(purgeTrackIds)
      appendOutput('Non-curated purge completed: ' + result.deleted + ' tracks removed. Deletion history retained for ' + result.historyRetentionDays + ' days.')
      setPurgeReviewOpen(false)
      setPurgeTracks([])
      setPurgeTrackIds([])
      await load()
    } catch (err) {
      setPurgeError(err.message || 'Could not purge non-curated music')
      appendOutput('Non-curated purge failed: ' + (err.message || 'unknown error'))
    } finally { setPurgeBusy(false) }
  }

  const openDeletedHistory = async () => {
    setHistoryOpen(true)
    setHistoryLoading(true)
    try {
      const result = await fetchDeletedMusicHistory()
      setDeletedHistory(result.entries || [])
      appendOutput('Viewed recently deleted music history.')
    } catch (err) {
      setPurgeError(err.message || 'Could not load deleted music history')
    } finally { setHistoryLoading(false) }
  }


  const handleCurateTrack = async () => {
    const trackId = activeDetail?.data?.item?.id || activeDetail?.item?.id
    const title = activeDetail?.data?.item?.title || activeDetail?.item?.title || 'selected track'
    if (!trackId || curateBusy) return
    setCurateBusy(true)
    appendOutput('Curating song: ' + title + '.')
    try {
      await curateMusicTrack(trackId)
      appendOutput('Song curated successfully: ' + title + '.')
      setActiveDetail(null)
      setDetailCache(current => { const next = { ...current }; delete next['track:' + trackId]; return next })
      await load()
    } catch (err) {
      appendOutput('Song curation failed for ' + title + ': ' + (err.message || 'unknown error'))
      setError(err.message || 'Could not curate this song')
    } finally { setCurateBusy(false) }
  }

  const handleUncurateTrack = async () => {
    const trackId = activeDetail?.data?.item?.id || activeDetail?.item?.id
    const title = activeDetail?.data?.item?.title || activeDetail?.item?.title || 'selected track'
    if (!trackId || curateBusy) return
    setCurateBusy(true)
    appendOutput('Removing curation from song: ' + title + '.')
    try {
      await uncurateMusicTrack(trackId)
      appendOutput('Curation removed successfully: ' + title + '.')
      setActiveDetail(null)
      setDetailCache(current => { const next = { ...current }; delete next['track:' + trackId]; return next })
      await load()
    } catch (err) {
      appendOutput('Could not remove curation from ' + title + ': ' + (err.message || 'unknown error'))
      setError(err.message || 'Could not remove curation from this song')
    } finally { setCurateBusy(false) }
  }

  const handleRowCurate = async track => {
    if (!track?.id || rowCurationBusyTrackId) return
    if (curationConfirmTrackId !== track.id) {
      setCurationConfirmTrackId(track.id)
      return
    }
    setRowCurationBusyTrackId(track.id)
    appendOutput('Curating song: ' + track.title + '.')
    try {
      await curateMusicTrack(track.id)
      appendOutput('Song curated successfully: ' + track.title + '.')
      setCurationConfirmTrackId(null)
      setDetailCache(current => { const next = { ...current }; delete next['track:' + track.id]; return next })
      await load()
    } catch (err) {
      appendOutput('Song curation failed for ' + track.title + ': ' + (err.message || 'unknown error'))
      setError(err.message || 'Could not curate this song')
    } finally { setRowCurationBusyTrackId(null) }
  }

  const toggleExpanded = async (kind, id) => {
    const key = `${kind}:${id}`
    const opening = !expanded[key]
    setExpanded(current => ({ ...current, [key]: opening }))
    appendOutput((opening ? 'Expanded ' : 'Collapsed ') + kind + ' ' + id + '.')
    if (opening) await getDetail(kind, id)
  }
  const startScan = async () => {
    setScanLoading(true); setError('')
    appendOutput('Starting a Music Management library scan.')
    try { await startMusicCatalogScan(); appendOutput('Library scan request accepted.'); await refreshScan() }
    catch (err) { appendOutput('Could not start library scan: ' + (err.message || 'unknown error')); setError(err.message || 'Could not start library scan') }
    finally { setScanLoading(false) }
  }
  const submitSearch = event => { event.preventDefault(); setOffset(0); setSearch(searchInput.trim()) }
  const clearCatalogResults = () => {
    requestSequence.current += 1
    setData(current => ({ ...current, tracks: [], albums: [], artists: [], total: 0 }))
    setLoading(true)
    setError('')
  }
  const updateSearchInput = value => {
    const nextSearch = value.trim()
    setSearchInput(value)
    if (nextSearch !== search) {
      // Invalidate any in-flight response and clear old rows immediately so
      // they cannot be mistaken for matches while the debounced query loads.
      clearCatalogResults()
    } else if (loading && data.total === 0) {
      // If the user types a new value and then returns to the currently
      // applied query before the debounce expires, reload that query rather
      // than leaving the cleared list stuck in a loading state.
      load()
    }
  }
  const changeView = nextView => {
    clearCatalogResults()
    setOffset(0)
    setSearch(searchInput.trim())
    setView(nextView)
    appendOutput('Changed catalogue view to ' + nextView + '.')
    setExpanded({})
  }
  const changeScope = nextScope => {
    clearCatalogResults()
    setOffset(0)
    setSearch(searchInput.trim())
    setScope(nextScope)
    appendOutput('Changed catalogue scope to ' + nextScope + '.')
  }

  const scan = data.scan
  const scanning = scan?.status === 'queued' || scan?.status === 'running'
  const progress = scan?.totalFiles > 0 ? Math.min(100, Math.round((scan.processedFiles / scan.totalFiles) * 100)) : 0
  const rows = view === 'albums' ? data.albums : view === 'artists' ? data.artists : data.tracks
  const viewLabel = view === 'albums' ? 'Albums' : view === 'artists' ? 'Artists' : 'Tracks'

  if (!enabled) return <div className="rounded-2xl border border-white/10 bg-white/[0.03] p-8 text-center">
    <span className="mx-auto mb-4 block text-4xl text-white/40">♫</span>
    <h2 className="text-lg font-semibold text-white">Music catalogue unavailable</h2>
    <p className="mt-2 text-sm text-white/60">Music Management requires the tenant database catalogue, which is not enabled in this installation mode.</p>
  </div>

  const detail = activeDetail?.data
  const detailItem = detail?.item || activeDetail?.item
  const detailTitle = detailItem?.title || detailItem?.name || activeDetail?.item?.title || activeDetail?.item?.name || 'Music details'

  return <div className="space-y-6 text-white">
    <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <div className="flex items-center gap-2 text-white/50"><span className="text-base">♫</span><span className="text-xs font-medium uppercase tracking-[0.18em]">Your library</span></div>
        <h1 className="mt-2 text-2xl font-semibold">Music Management</h1>
        <p className="mt-1 text-sm text-white/55">Browse and organize the music stored in your personal library.</p>
      </div>
      <button type="button" onClick={startScan} disabled={scanLoading || scanning} className="inline-flex items-center justify-center gap-2 rounded-xl border border-white/15 bg-white/10 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-white/15 disabled:cursor-not-allowed disabled:opacity-50">
        <span className={scanLoading || scanning ? 'animate-spin' : ''}>{scanLoading || scanning ? '↻' : '⌕'}</span>
        {scanning ? 'Scanning library…' : scan?.status === 'completed' ? 'Scan library again' : 'Scan library'}
      </button>
    </div>

    {scan && <div className="rounded-xl border border-white/10 bg-white/[0.035] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-sm font-medium text-white">{scanning ? 'Library scan in progress' : scan.status === 'completed' ? 'Last library scan completed' : 'Last library scan failed'}</div>
        <div className="text-xs text-white/50">{scan.processedFiles.toLocaleString()} / {scan.totalFiles.toLocaleString()} files</div>
      </div>
      <div className="mt-3 h-2 overflow-hidden rounded-full bg-white/10"><div className="h-full rounded-full bg-sky-400 transition-all" style={{ width: `${progress}%` }} /></div>
      {scan.error && <p className="mt-3 text-xs text-amber-200/80">{scan.error}</p>}
    </div>}

    {error && <div className="rounded-xl border border-red-400/20 bg-red-400/10 px-4 py-3 text-sm text-red-100">{error}</div>}

    <section className="rounded-xl border border-white/10 bg-white/[0.035] p-3">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="text-[10px] uppercase tracking-[2px] text-white/45">Music Management output</div>
          <div className="mt-1 h-5 overflow-hidden text-ellipsis whitespace-nowrap text-[11px] text-white/65" title={outputLines[outputLines.length - 1] || 'Output will appear here.'}>
            {outputLines[outputLines.length - 1] || 'Output will appear here.'}
          </div>
        </div>
        <button type="button" onClick={() => setOutputExpanded(true)} className="shrink-0 rounded-full border border-white/20 px-3 py-1.5 text-[11px] text-white/70 hover:text-white">Expand output</button>
      </div>
    </section>


    <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
      <div className="flex flex-wrap gap-1 rounded-xl border border-white/10 bg-black/10 p-1">
        <button type="button" className={buttonClass(view === 'tracks')} onClick={() => changeView('tracks')}>Tracks</button>
        <button type="button" className={buttonClass(view === 'albums')} onClick={() => changeView('albums')}>Albums</button>
        <button type="button" className={buttonClass(view === 'artists')} onClick={() => changeView('artists')}>Artists</button>
      </div>
      <div className="flex min-w-0 flex-col gap-3 sm:flex-row sm:items-center lg:flex-nowrap">
        <div className="flex shrink-0 flex-nowrap items-center gap-1 rounded-xl border border-white/10 bg-black/10 p-1">
          <button type="button" className={buttonClass(scope === 'all')} onClick={() => changeScope('all')}>All music</button>
          <button type="button" className={buttonClass(scope === 'curated')} onClick={() => changeScope('curated')}>Curated</button>
          <button type="button" className={buttonClass(scope === 'non-curated')} onClick={() => changeScope('non-curated')}>Non-curated</button>
        </div>
        <form onSubmit={submitSearch} className="flex w-full gap-2 sm:w-auto lg:max-w-md">
          <div className="relative min-w-0 flex-1">
            <span className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-white/35">⌕</span>
            <input value={searchInput} onChange={event => updateSearchInput(event.target.value)} placeholder={`Filter ${viewLabel.toLowerCase()}`} aria-label={`Filter ${viewLabel.toLowerCase()}`} className="w-full rounded-xl border border-white/10 bg-black/20 py-2.5 pl-9 pr-3 text-sm text-white outline-none placeholder:text-white/35 focus:border-white/25" />
          </div>
          {searchInput && <button type="button" onClick={() => updateSearchInput('')} className="rounded-xl border border-white/10 bg-white/10 px-3 text-sm text-white/75 hover:bg-white/15" aria-label="Clear filter">Clear</button>}
        </form>
      </div>
    </div>
    <div className="flex min-h-10 items-center justify-end">
      <button type="button" onClick={openPurgeReview} className="shrink-0 rounded-lg border border-red-300/20 bg-red-300/[0.06] px-3 py-2 text-xs text-red-100/70 transition hover:border-red-300/40 hover:bg-red-300/10 hover:text-red-50">Purge non-curated music</button>
    </div>

    <div className="overflow-hidden rounded-2xl border border-white/10 bg-black/10">
      <div className="flex items-center justify-between border-b border-white/10 px-4 py-3">
        <div className="flex items-center gap-2 text-sm font-medium"><span className="text-white/50">♫</span>{viewLabel}<span className="text-xs font-normal text-white/40">{data.total.toLocaleString()}</span></div>
        <button type="button" onClick={() => { appendOutput('Refreshing the Music Management catalogue.'); load() }} disabled={loading} className="rounded-lg p-2 text-white/50 hover:bg-white/10 hover:text-white disabled:opacity-40" aria-label="Refresh library"><span className={loading ? 'animate-spin' : ''}>↻</span></button>
      </div>

      {rows.length === 0 ? <div className="px-6 py-14 text-center">
        <span className="mx-auto mb-3 block text-3xl text-white/25">♫</span>
        <p className="text-sm font-medium text-white/75">{loading ? 'Loading your library…' : scanning ? 'Your music is being indexed…' : scan ? `No matching ${viewLabel.toLowerCase()} found` : 'Your library has not been indexed yet'}</p>
        <p className="mt-1 text-xs text-white/45">{scan ? 'Try another search or scope, or scan the library again.' : 'Start a library scan to populate Music Management.'}</p>
      </div> : view === 'tracks' ? <div className="divide-y divide-white/[0.06]">
        {data.tracks.map(track => <div key={track.id} className="flex items-center gap-2 border-b border-white/[0.04] last:border-0">
          <div className="min-w-0 flex-1"><TrackRow track={track} onOpen={() => openDetail('track', track)} /></div>
          {!track.curated && <button ref={curationConfirmTrackId === track.id ? curationConfirmButtonRef : null} type="button" onClick={() => handleRowCurate(track)} disabled={rowCurationBusyTrackId !== null} className={`shrink-0 rounded-full border px-4 py-2 text-xs font-medium transition-colors disabled:cursor-wait disabled:opacity-50 ${curationConfirmTrackId === track.id ? 'border-emerald-400/50 bg-emerald-400/20 text-emerald-200 hover:bg-emerald-400/30' : 'border-white/20 bg-transparent text-white/65 hover:border-white/35 hover:bg-white/[0.06] hover:text-white'}`}>
            {rowCurationBusyTrackId === track.id ? 'Curating…' : curationConfirmTrackId === track.id ? 'Confirm' : 'Curate'}
          </button>}
        </div>)}
      </div> : view === 'albums' ? <div className="divide-y divide-white/[0.06]">
        {data.albums.map(album => {
          const key = `album:${album.id}`
          const child = detailCache[key]
          return <div key={album.id}>
            <div className="flex items-center gap-2 px-2">
              <button type="button" aria-label={expanded[key] ? 'Collapse album tracks' : 'Expand album tracks'} onClick={() => toggleExpanded('album', album.id)} className="rounded-md p-2 text-white/45 hover:bg-white/10 hover:text-white">{expanded[key] ? '⌄' : '›'}</button>
              <button type="button" onClick={() => openDetail('album', album)} className="flex min-w-0 flex-1 items-center justify-between gap-3 py-3 pr-2 text-left transition hover:bg-white/[0.035]">
                <span className="flex min-w-0 items-center gap-3"><ArtworkThumb kind="album" id={album.id} /><span className="min-w-0"><span className="block truncate text-sm font-medium text-white">{album.title}</span><span className="mt-1 block truncate text-xs text-white/55">{album.artistCredit || album.mainArtist || 'Unknown artist'}{album.releaseYear ? ` · ${album.releaseYear}` : ''}</span><span className="mt-1 block truncate text-[11px] text-white/35">{album.relativePath}</span></span></span>
                <span className="flex shrink-0 items-center gap-3 text-xs text-white/50"><span>{album.trackCount} tracks</span><span className={album.curated ? 'text-emerald-300/80' : 'text-white/40'}>{album.curated ? 'Curated' : 'Non-curated'}</span></span>
              </button>
            </div>
            {expanded[key] && <div className="ml-8 border-l border-white/10">{detailLoading[key] ? <p className="px-4 py-3 text-xs text-white/45">Loading tracks…</p> : (child?.tracks || []).map(track => <TrackRow key={track.id} track={track} nested onOpen={() => openDetail('track', track)} />)}</div>}
          </div>
        })}
      </div> : <div className="divide-y divide-white/[0.06]">
        {data.artists.map(artist => {
          const key = `artist:${artist.id}`
          const child = detailCache[key]
          return <div key={artist.id}>
            <div className="flex items-center gap-2 px-2">
              <button type="button" aria-label={expanded[key] ? 'Collapse artist albums' : 'Expand artist albums'} onClick={() => toggleExpanded('artist', artist.id)} className="rounded-md p-2 text-white/45 hover:bg-white/10 hover:text-white">{expanded[key] ? '⌄' : '›'}</button>
              <button type="button" onClick={() => openDetail('artist', artist)} className="flex min-w-0 flex-1 items-center justify-between gap-3 py-3 pr-2 text-left transition hover:bg-white/[0.035]">
                <span className="flex min-w-0 items-center gap-3"><ArtworkThumb kind="artist" id={artist.id} /><span className="min-w-0"><span className="block truncate text-sm font-medium text-white">{artist.name}</span>{artist.sortName && artist.sortName !== artist.name && <span className="mt-1 block truncate text-xs text-white/40">{artist.sortName}</span>}</span></span>
                <span className="flex shrink-0 items-center gap-3 text-xs text-white/50"><span>{artist.albumCount} albums</span><span>{artist.trackCount} tracks</span></span>
              </button>
            </div>
            {expanded[key] && <div className="ml-8 border-l border-white/10">
              {detailLoading[key] ? <p className="px-4 py-3 text-xs text-white/45">Loading albums…</p> : (child?.albums || []).map(album => {
                const albumKey = `album:${album.id}`
                const albumDetail = detailCache[albumKey]
                return <div key={album.id}>
                  <div className="flex items-center gap-2 px-2">
                    <button type="button" aria-label={expanded[albumKey] ? 'Collapse album tracks' : 'Expand album tracks'} onClick={() => toggleExpanded('album', album.id)} className="rounded-md p-2 text-white/45 hover:bg-white/10 hover:text-white">{expanded[albumKey] ? '⌄' : '›'}</button>
                    <button type="button" onClick={() => openDetail('album', album)} className="flex min-w-0 flex-1 items-center justify-between gap-3 py-3 pr-2 text-left hover:bg-white/[0.035]">
                      <span className="flex min-w-0 items-center gap-3"><ArtworkThumb kind="album" id={album.id} size="h-9 w-9" /><span className="min-w-0"><span className="block truncate text-sm text-white/90">{album.title}</span><span className="mt-1 block truncate text-xs text-white/45">{album.releaseYear || 'Year unknown'} · {album.trackCount} tracks</span></span></span>
                    </button>
                  </div>
                  {expanded[albumKey] && <div className="ml-8 border-l border-white/10">{detailLoading[albumKey] ? <p className="px-4 py-3 text-xs text-white/45">Loading tracks…</p> : (albumDetail?.tracks || []).map(track => <TrackRow key={track.id} track={track} nested onOpen={() => openDetail('track', track)} />)}</div>}
                </div>
              })}
            </div>}
          </div>
        })}
      </div>}

      {data.total > PAGE_SIZE && <div className="flex items-center justify-between border-t border-white/10 px-4 py-3">
        <span className="text-xs text-white/45">Showing {offset + 1}–{Math.min(offset + rows.length, data.total)} of {data.total.toLocaleString()}</span>
        <div className="flex gap-2">
          <button type="button" onClick={() => { appendOutput('Moved to the previous catalogue page.'); setOffset(Math.max(0, offset - PAGE_SIZE)) }} disabled={offset === 0} className="rounded-lg border border-white/10 px-3 py-1.5 text-xs text-white/70 disabled:opacity-30">Previous</button>
          <button type="button" onClick={() => { appendOutput('Moved to the next catalogue page.'); setOffset(offset + PAGE_SIZE) }} disabled={offset + PAGE_SIZE >= data.total} className="rounded-lg border border-white/10 px-3 py-1.5 text-xs text-white/70 disabled:opacity-30">Next</button>
        </div>
      </div>}
    </div>


    {activeDetail && <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4" onMouseDown={event => { if (event.target === event.currentTarget) setActiveDetail(null) }}>
      <section role="dialog" aria-modal="true" aria-labelledby="music-detail-title" className="max-h-[85vh] w-full max-w-2xl overflow-y-auto rounded-2xl border border-white/15 bg-[#111817] shadow-2xl">
        <header className="sticky top-0 flex items-start justify-between gap-4 border-b border-white/10 bg-[#111817] px-5 py-4">
          <div className="flex min-w-0 items-center gap-3"><ArtworkThumb kind={activeDetail.kind} id={activeDetail.item.id} size="h-14 w-14" /><div className="min-w-0"><div className="text-[10px] uppercase tracking-[0.18em] text-white/40">{activeDetail.kind} details</div><h2 id="music-detail-title" className="mt-1 truncate text-xl font-semibold text-white">{detailTitle}</h2></div></div>
          <button type="button" onClick={() => setActiveDetail(null)} className="rounded-lg px-3 py-1.5 text-white/60 hover:bg-white/10 hover:text-white" aria-label="Close details">✕</button>
        </header>
        <div className="space-y-5 p-5">
          {activeDetail.loading && !detail && <p className="text-sm text-white/50">Loading metadata…</p>}
          {detail && activeDetail.kind === 'track' && (() => {
            const item = detail.item || {}
            const mainArtist = item.mainArtist || item.artistCredit || ''
            const artistCredit = item.artistCredit || ''
            const structuredArtistCredits = Array.isArray(item.artistCredits) ? item.artistCredits : []
            const creditedArtistNames = structuredArtistCredits.map(credit => credit?.name).filter(Boolean)
            const otherArtists = creditedArtistNames.length
              ? [...new Set(creditedArtistNames.filter(name => name !== mainArtist))]
              : (artistCredit && artistCredit !== mainArtist ? [artistCredit] : [])
            const compactFields = new Set(['title', 'titleTranslated', 'translatedTitle', 'artistCredit', 'mainArtist', 'album', 'albumTranslated', 'translatedAlbum', 'durationMs', 'curated'])
            const knownFields = new Set(['id', ...compactFields, 'relativePath', 'releaseYear', 'albumArtistCredit', 'bpm', 'trackNumber', 'discNumber', 'replayGainTrackGain', 'replayGainTrackPeak', 'replayGainAlbumGain', 'replayGainAlbumPeak', 'musicBrainzRecordingId', 'musicBrainzTrackId', 'musicBrainzArtistId'])
            const extraFields = Object.entries(item).filter(([key, value]) => !knownFields.has(key) && value !== null && value !== undefined && value !== '')
            return <div className="space-y-3">
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <DetailField label="Title" value={item.title} />
                <DetailField label="Translated title" value={item.titleTranslated || item.translatedTitle} />
                <DetailField label="Main artist" value={mainArtist} />
                {otherArtists.length > 0 && <DetailField label="Other artist credits" value={otherArtists.join(' · ')} />}
                <DetailField label="Album" value={item.album} />
                <DetailField label="Translated album" value={item.albumTranslated || item.translatedAlbum} />
                <DetailField label="Duration" value={formatDuration(item.durationMs)} />
                <DetailField label="Curation" value={item.curated ? 'Curated' : 'Not curated'} />
              </div>
              <div className="space-y-3 rounded-xl border border-emerald-300/20 bg-emerald-300/[0.035] p-4">
                <div><h3 className="text-sm font-semibold text-white">Title romanisation and translation</h3><p className="mt-1 text-xs leading-relaxed text-white/55">Keep the original title intact. Add or edit a romanised title and translation independently; changes are previewed and backed up before they are accepted.</p></div>
                <label className="block text-xs text-white/65">Romanised title
                  <input value={titleVariantDraft.romanized} onChange={event => { setTitleVariantDraft(current => ({ ...current, romanized: event.target.value })); setTitleVariantProposal(null) }} placeholder="Enter the title in Latin script" className="mt-1.5 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white outline-none focus:border-emerald-300/50" />
                </label>
                <label className="block text-xs text-white/65">Translated title
                  <input value={titleVariantDraft.translated} onChange={event => { setTitleVariantDraft(current => ({ ...current, translated: event.target.value })); setTitleVariantProposal(null) }} placeholder="Enter a translation (optional)" className="mt-1.5 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white outline-none focus:border-emerald-300/50" />
                </label>
                {titleVariantProposal?.changes?.length > 0 && <div className="rounded-lg border border-white/10 bg-black/20 p-3"><div className="mb-2 text-xs font-semibold uppercase tracking-wide text-white/55">Proposed changes</div><div className="space-y-2">{titleVariantProposal.changes.map(change => <div key={change.field} className="grid gap-1 text-xs sm:grid-cols-2"><div className="text-white/45">{change.field.replaceAll('_', ' ')}</div><div className="break-all text-white/80">{change.current || '—'} <span className="text-emerald-300">→</span> {change.proposed || '—'}</div></div>)}</div></div>}
                {titleVariantMessage && <p className="text-xs text-emerald-100/80" role="status">{titleVariantMessage}</p>}
                <div className="flex flex-wrap gap-2">
                  {!titleVariantProposal && <><button type="button" onClick={findVerifiedRomanisation} disabled={titleVariantBusy} className="rounded-lg border border-white/15 bg-white/5 px-3 py-2 text-xs text-white/75 hover:bg-white/10 disabled:opacity-50">{titleVariantBusy ? 'Searching…' : 'Find verified romanisation'}</button><button type="button" onClick={previewTitleVariantChanges} disabled={titleVariantBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs font-medium text-emerald-100 disabled:opacity-50">{titleVariantBusy ? 'Preparing…' : 'Preview title changes'}</button></>}
                  {titleVariantProposal?.status === 'pending' && <button type="button" onClick={applyTitleVariantChanges} disabled={titleVariantBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100 disabled:opacity-50">Apply changes</button>}
                  {titleVariantProposal?.status === 'applied' && <><button type="button" onClick={acceptTitleVariantChanges} disabled={titleVariantBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100 disabled:opacity-50">Accept changes</button><button type="button" onClick={restoreTitleVariantChanges} disabled={titleVariantBusy} className="rounded-lg border border-amber-300/30 bg-amber-300/10 px-3 py-2 text-xs text-amber-100 disabled:opacity-50">Restore original</button></>}
                </div>
              </div>
              <div className="space-y-3 rounded-xl border border-violet-300/20 bg-violet-300/[0.035] p-4">
                <div><h3 className="text-sm font-semibold text-white">MusicBrainz artist-credit alternatives</h3><p className="mt-1 text-xs leading-relaxed text-white/55">Research checks the complete credit and every contiguous grouping independently for both the track artist and album artist. Provider errors return no partial alternatives.</p></div>
                {!artistCreditResearch && <button type="button" onClick={researchArtistCredits} disabled={artistCreditResearchBusy} className="rounded-lg border border-violet-300/30 bg-violet-300/10 px-3 py-2 text-xs text-violet-100 hover:bg-violet-300/15 disabled:opacity-50">{artistCreditResearchBusy ? 'Researching MusicBrainz…' : 'Research artist-credit alternatives'}</button>}
                {artistCreditResearchError && <p role="alert" className="text-xs text-amber-100">{artistCreditResearchError}</p>}
                {artistCreditResearch && ['artist', 'album_artist'].map(field => {
                  const credit = artistCreditResearch.credits?.[field]
                  if (!credit) return null
                  return <div key={field} className="space-y-2 rounded-lg border border-white/10 bg-black/15 p-3">
                    <div className="text-xs font-semibold uppercase tracking-wide text-white/65">{field === 'artist' ? 'Track artist credit' : 'Album artist credit'}</div>
                    <div className="break-words text-xs text-white/45">Original: {credit.original}</div>
                    {!credit.complete && <p className="text-xs text-amber-100">{credit.reason || 'MusicBrainz research was incomplete; no partial alternatives are shown.'}</p>}
                    {(credit.candidates || []).map((candidate, index) => <div key={candidate.artists?.map(artist => artist.mbid).join('|') || index} className="rounded-lg border border-white/10 p-2">
                      <div className="flex flex-wrap items-center justify-between gap-2"><span className="text-xs font-medium text-white/85">{candidate.artists?.map(artist => artist.name + (artist.join_phrase || '')).join('')}</span>{candidate.exact_match && <span className="rounded-full bg-emerald-300/10 px-2 py-0.5 text-[10px] text-emerald-100">Exact whole-credit match</span>}</div>
                      <div className="mt-1 space-y-1">{(candidate.artists || []).map(artist => <div key={artist.mbid} className="break-all text-[10px] text-white/40">{artist.role}: {artist.name} · MBID {artist.mbid}{artist.sort_name ? ' · sort: ' + artist.sort_name : ''}</div>)}</div>
                      <p className="mt-1 text-[10px] text-white/35">{candidate.evidence}</p>
                      <button type="button" onClick={() => useArtistCreditCandidate(field, candidate)} className="mt-2 rounded-md border border-violet-300/25 px-2.5 py-1.5 text-[11px] text-violet-100 hover:bg-violet-300/10">Use this alternative</button>
                    </div>)}
                  </div>
                })}
                <>
                  <label className="block text-xs text-white/65">Editable track artist credit<input value={artistCreditDraft.artist} onChange={event => { setArtistCreditDraft(current => ({ ...current, artist: event.target.value })); setArtistCreditProposal(null) }} className="mt-1 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white" /></label>
                  <label className="block text-xs text-white/65">Editable album artist credit<input value={artistCreditDraft.album_artist} onChange={event => { setArtistCreditDraft(current => ({ ...current, album_artist: event.target.value })); setArtistCreditProposal(null) }} className="mt-1 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white" /></label>
                  {artistCreditProposal?.changes?.length > 0 && <div className="rounded-lg border border-white/10 bg-black/20 p-3"><div className="mb-2 text-xs font-semibold text-white/60">Proposed tag changes</div>{artistCreditProposal.changes.map(change => <div key={change.field} className="grid gap-1 py-1 text-xs sm:grid-cols-2"><span className="text-white/45">{change.field}</span><span className="break-words text-white/80">{change.current || '—'} → {change.proposed || '—'}</span></div>)}</div>}
                  {artistCreditMessage && <p role="status" className="text-xs text-violet-100/80">{artistCreditMessage}</p>}
                  <div className="flex flex-wrap gap-2">
                    {!artistCreditProposal && <button type="button" onClick={previewArtistCreditChanges} disabled={artistCreditBusy} className="rounded-lg border border-violet-300/30 bg-violet-300/10 px-3 py-2 text-xs text-violet-100 disabled:opacity-50">Preview credit changes</button>}
                    {artistCreditProposal?.status === 'pending' && <button type="button" onClick={applyArtistCreditChanges} disabled={artistCreditBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100 disabled:opacity-50">Apply changes</button>}
                    {artistCreditProposal?.status === 'applied' && <><button type="button" onClick={acceptArtistCreditChanges} disabled={artistCreditBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100 disabled:opacity-50">Accept changes</button><button type="button" onClick={restoreArtistCreditChanges} disabled={artistCreditBusy} className="rounded-lg border border-amber-300/30 bg-amber-300/10 px-3 py-2 text-xs text-amber-100 disabled:opacity-50">Restore original</button></>}
                  </div>
                </>
              </div>
              <button type="button" onClick={() => setMetadataExpanded(value => !value)} aria-expanded={metadataExpanded} className="flex w-full items-center justify-between rounded-lg border border-white/10 bg-white/[0.04] px-3 py-2.5 text-sm text-white/75 transition hover:bg-white/[0.08] hover:text-white">
                <span>{metadataExpanded ? 'Hide additional metadata' : 'Show all metadata'}</span>
                <span aria-hidden="true" className="text-lg">{metadataExpanded ? '⌃' : '⌄'}</span>
              </button>
              {metadataExpanded && <div className="grid grid-cols-1 gap-2 border-t border-white/10 pt-3 sm:grid-cols-2">
                <DetailField label="Artist credit" value={item.artistCredit} />
                <DetailField label="Artist roles" value={Array.isArray(item.artistCredits) ? item.artistCredits.map(credit => [credit.name, credit.role].filter(Boolean).join(' · ')).join(' | ') : null} />
                <DetailField label="Album artist" value={item.albumArtistCredit} />
                <DetailField label="Album artist roles" value={Array.isArray(item.albumArtistCredits) ? item.albumArtistCredits.map(credit => [credit.name, credit.role].filter(Boolean).join(' · ')).join(' | ') : null} />
                <DetailField label="Release year" value={item.releaseYear || null} />
                <DetailField label="Track number" value={item.trackNumber} />
                <DetailField label="Disc number" value={item.discNumber} />
                <DetailField label="BPM" value={item.bpm} />
                <DetailField label="Track ReplayGain" value={formatGain(item.replayGainTrackGain)} />
                <DetailField label="Track peak" value={item.replayGainTrackPeak} />
                <DetailField label="Album ReplayGain" value={formatGain(item.replayGainAlbumGain)} />
                <DetailField label="Album peak" value={item.replayGainAlbumPeak} />
                <DetailField label="MusicBrainz recording ID" value={item.musicBrainzRecordingId} />
                <DetailField label="MusicBrainz track ID" value={item.musicBrainzTrackId} />
                <DetailField label="MusicBrainz artist ID" value={item.musicBrainzArtistId} />
                <div className="sm:col-span-2 space-y-3 rounded-xl border border-violet-300/20 bg-violet-300/[0.035] p-4">
                  <div>
                    <h3 className="text-sm font-semibold text-white">Preferred artist names for Navidrome</h3>
                    <p className="mt-1 text-xs leading-relaxed text-white/55">Optional, persistent display-name overrides keyed by MusicBrainz Artist ID. They affect future verified-release artist tags only; the original MusicBrainz IDs and ordered artist credits remain unchanged.</p>
                  </div>
                  {trackPreferenceCredits(item).length === 0
                    ? <p className="text-xs text-white/45">No MusicBrainz artist IDs are attached to this track's artist credits yet.</p>
                    : trackPreferenceCredits(item).map(credit => {
                      const id = String(credit.musicBrainzArtistId).toLowerCase()
                      const saved = preferredArtistNames[id] || ''
                      return <div key={id} className="grid gap-2 rounded-lg border border-white/[0.07] p-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)_auto] sm:items-center">
                        <div className="min-w-0">
                          <div className="text-sm text-white/85">{credit.name}</div>
                          <div className="mt-1 break-all text-[10px] text-white/35">{id}</div>
                          {saved && <div className="mt-1 text-[10px] text-violet-200/80">Preferred: {saved}</div>}
                        </div>
                        <input value={preferredArtistNameDrafts[id] ?? saved} onChange={event => setPreferredArtistNameDrafts(current => ({ ...current, [id]: event.target.value }))} placeholder="Use MusicBrainz name by default" className="min-w-0 rounded border border-white/10 bg-black/30 px-2 py-2 text-xs text-white" />
                        <div className="flex flex-wrap gap-2">
                          <button type="button" onClick={() => savePreferredArtistName(id)} disabled={!!preferredArtistNameBusy[id] || !String(preferredArtistNameDrafts[id] ?? saved).trim()} className="rounded border border-violet-300/30 px-3 py-2 text-xs text-violet-100 disabled:opacity-40">{preferredArtistNameBusy[id] ? 'Saving…' : 'Save'}</button>
                          {saved && <button type="button" onClick={() => clearPreferredArtistName(id)} disabled={!!preferredArtistNameBusy[id]} className="rounded border border-white/15 px-3 py-2 text-xs text-white/65 disabled:opacity-40">Reset</button>}
                        </div>
                      </div>
                    })}
                  {preferredArtistNameMessage && <p className="text-xs text-white/65">{preferredArtistNameMessage}</p>}
                </div>
                <div className="sm:col-span-2 space-y-3 rounded-xl border border-sky-300/20 bg-sky-300/[0.04] p-4">
                  <div>
                    <h3 className="text-sm font-semibold text-white">Manual MusicBrainz identifiers</h3>
                    <p className="mt-1 text-xs leading-relaxed text-white/55">Assign the exact recording/track MBID and artist MBID used by MusicBrainz. The track ID is written using the standard MusicBrainz track tag read by ListenBrainz-compatible scrobblers. Only fields you edit are changed; untouched identifiers are preserved.</p>
                  </div>
                  <label className="block text-xs text-white/65">
                    MusicBrainz track / recording ID
                    <input value={identifierDraft.track} onChange={event => { setIdentifierDraft(current => ({ ...current, track: event.target.value })); setIdentifierDirty(current => ({ ...current, track: true })); setIdentifierProposal(null) }} placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" spellCheck="false" className="mt-1.5 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white outline-none focus:border-sky-300/50" />
                  </label>
                  <label className="block text-xs text-white/65">
                    MusicBrainz artist ID
                    <input value={identifierDraft.artist} onChange={event => { setIdentifierDraft(current => ({ ...current, artist: event.target.value })); setIdentifierDirty(current => ({ ...current, artist: true })); setIdentifierProposal(null) }} placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" spellCheck="false" className="mt-1.5 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white outline-none focus:border-sky-300/50" />
                  </label>
                  {identifierProposal?.changes?.length > 0 && <div className="rounded-lg border border-white/10 bg-black/20 p-3">
                    <div className="mb-2 text-xs font-semibold uppercase tracking-wide text-white/55">Proposed changes</div>
                    <div className="space-y-2">{identifierProposal.changes.map(change => <div key={change.field} className="grid gap-1 text-xs sm:grid-cols-2"><div className="text-white/45">{change.field.replaceAll('_', ' ')}</div><div className="break-all text-white/80">{change.current || '—'} <span className="text-sky-300">→</span> {change.proposed || '—'}</div></div>)}</div>
                  </div>}
                  {identifierMessage && <p className="text-xs text-sky-100/80" role="status">{identifierMessage}</p>}
                  <div className="flex flex-wrap gap-2">
                    {!identifierProposal && <button type="button" onClick={previewIdentifierRepair} disabled={identifierBusy} className="rounded-lg border border-sky-300/30 bg-sky-300/10 px-3 py-2 text-xs font-medium text-sky-100 hover:bg-sky-300/15 disabled:opacity-50">{identifierBusy ? 'Preparing…' : 'Preview identifier changes'}</button>}
                    {identifierProposal?.status === 'pending' && <button type="button" onClick={applyIdentifierRepair} disabled={identifierBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs font-medium text-emerald-100 hover:bg-emerald-300/15 disabled:opacity-50">{identifierBusy ? 'Applying…' : 'Apply changes'}</button>}
                    {identifierProposal?.status === 'applied' && <>
                      <button type="button" onClick={acceptIdentifierRepair} disabled={identifierBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs font-medium text-emerald-100 hover:bg-emerald-300/15 disabled:opacity-50">{identifierBusy ? 'Saving…' : 'Accept changes'}</button>
                      <button type="button" onClick={restoreIdentifierRepair} disabled={identifierBusy} className="rounded-lg border border-amber-300/30 bg-amber-300/10 px-3 py-2 text-xs font-medium text-amber-100 hover:bg-amber-300/15 disabled:opacity-50">Restore original</button>
                    </>}
                    {identifierProposal?.status === 'restored' && <>
                      <span className="self-center text-xs text-white/45">Original audio restored.</span>
                      <button type="button" onClick={() => { setIdentifierProposal(null); setIdentifierDirty({ track: false, artist: false }); setIdentifierMessage('') }} className="rounded-lg border border-white/15 px-3 py-2 text-xs text-white/75 hover:bg-white/10">Edit identifiers again</button>
                    </>}
                    {identifierProposal?.status === 'accepted' && <span className="self-center text-xs text-emerald-100/70">Identifiers accepted.</span>}
                  </div>
                </div>
                <DetailField label="File path" value={item.relativePath} />
                {extraFields.map(([key, value]) => key === 'audioMetadata'
                  ? <div key={key} className="sm:col-span-2 min-w-0 rounded-lg border border-white/[0.07] bg-black/20 px-3 py-2">
                      <div className="text-[10px] uppercase tracking-wider text-white/40">Complete audio metadata (ffprobe)</div>
                      <pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-words text-[11px] leading-relaxed text-white/75">{JSON.stringify(value, null, 2)}</pre>
                    </div>
                  : <DetailField key={key} label={key.replace(/([A-Z])/g, ' $1').replace(/^./, char => char.toUpperCase())} value={typeof value === 'object' ? JSON.stringify(value) : value} />)}
              </div>}
            </div>
          })()}
          {detail && activeDetail.kind === 'track' && <div className="space-y-2 border-t border-white/10 pt-4">
            {!detail.item.curated
              ? <button type="button" onClick={handleCurateTrack} disabled={curateBusy || deleteBusy || identifierBusy || identifierProposal?.status === 'applied'} className="w-full rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-4 py-2.5 text-sm font-semibold text-emerald-100 transition hover:bg-emerald-300/15 disabled:cursor-not-allowed disabled:opacity-40">{curateBusy ? 'Curating…' : 'Curate song'}</button>
              : <button type="button" onClick={handleUncurateTrack} disabled={curateBusy || deleteBusy || identifierBusy || identifierProposal?.status === 'applied'} className="w-full rounded-lg border border-amber-300/30 bg-amber-300/10 px-4 py-2.5 text-sm font-semibold text-amber-100 transition hover:bg-amber-300/15 disabled:cursor-not-allowed disabled:opacity-40">{curateBusy ? 'Updating curation…' : 'Remove curation'}</button>}
            <button type="button" onClick={() => { setPurgeTrackRecord(false); setDeleteError(''); setDeleteConfirmOpen(true) }} disabled={deleteBusy || identifierBusy || identifierProposal?.status === 'applied'} className="w-full rounded-lg border border-red-400/40 bg-red-500/15 px-4 py-2.5 text-sm font-semibold text-red-100 transition hover:border-red-300/60 hover:bg-red-500/25 disabled:cursor-not-allowed disabled:opacity-40">Delete song</button>
            {identifierProposal?.status === 'applied' && <p className="mt-2 text-xs text-amber-100/70">Accept or restore the pending metadata repair before deleting this song.</p>}
          </div>}
          {detail && activeDetail.kind === 'album' && <div className="space-y-4">
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2"><DetailField label="Album" value={detail.item.title} /><DetailField label="Album artist" value={detail.item.artistCredit} /><DetailField label="Release year" value={detail.item.releaseYear || null} /><DetailField label="Track count" value={detail.item.trackCount} /><DetailField label="MusicBrainz release ID" value={detail.musicBrainzReleaseId} /><DetailField label="Release group ID" value={detail.musicBrainzReleaseGroupId} /><DetailField label="Folder" value={detail.item.relativePath} /><DetailField label="Curated" value={detail.item.curated ? 'Yes' : 'No'} /></div>
            <button type="button" onClick={openAlbumMetadataEditor} disabled={albumMetadataBusy} className="rounded-lg border border-violet-300/30 bg-violet-300/10 px-3 py-2 text-xs text-violet-100 disabled:opacity-50">{albumMetadataBusy ? 'Finding matching tracks…' : 'Edit album metadata across matching tracks'}</button>
            {albumMetadataEditorOpen && <div className="space-y-3 rounded-xl border border-violet-300/20 bg-violet-300/[0.035] p-4">
              <div><h3 className="text-sm font-semibold text-white">Propagate album metadata</h3><p className="mt-1 text-xs text-white/55">Matching releases are found using MusicBrainz release ID where available, otherwise album title and album artist. Choose exactly which tracks receive the changes; matching tracks in the other curation partition are not selected automatically.</p></div>
              <div className="grid gap-2 sm:grid-cols-3">
                <label className="text-xs text-white/65">Album title<input value={albumMetadataDraft.album} onChange={event => { setAlbumMetadataDraft(current => ({ ...current, album: event.target.value })); setAlbumMetadataProposals([]) }} className="mt-1 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white" /></label>
                <label className="text-xs text-white/65">Album artist<input value={albumMetadataDraft.album_artist} onChange={event => { setAlbumMetadataDraft(current => ({ ...current, album_artist: event.target.value })); setAlbumMetadataProposals([]) }} className="mt-1 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white" /></label>
                <label className="text-xs text-white/65">Release year<input value={albumMetadataDraft.date} onChange={event => { setAlbumMetadataDraft(current => ({ ...current, date: event.target.value })); setAlbumMetadataProposals([]) }} className="mt-1 w-full rounded-lg border border-white/15 bg-black/25 px-3 py-2 text-sm text-white" /></label>
              </div>
              <div className="max-h-64 space-y-1 overflow-y-auto rounded-lg border border-white/10 bg-black/15 p-2">
                {albumMetadataTargets.map(target => <label key={target.track_id} className="flex cursor-pointer items-start gap-2 rounded-md px-2 py-2 hover:bg-white/[0.04]">
                  <input type="checkbox" checked={albumMetadataSelected.includes(target.track_id)} disabled={albumMetadataBusy || albumMetadataProposals.length > 0} onChange={event => setAlbumMetadataSelected(current => event.target.checked ? [...current, target.track_id] : current.filter(id => id !== target.track_id))} className="mt-1" />
                  <EmbeddedArtwork path={target.relative_path} /><span className="min-w-0 flex-1"><span className="block truncate text-xs text-white/85">{target.title} · {target.artist || 'Unknown artist'}</span><span className="mt-0.5 block break-all text-[10px] text-white/40">{target.album_title} · {target.curated ? 'Curated' : 'Non-curated'} · {target.relative_path}</span></span>
                </label>)}
              </div>
              {albumMetadataProposals.length > 0 && <div className="space-y-1 rounded-lg border border-white/10 bg-black/15 p-2">
                <div className="mb-1 text-xs font-semibold text-white/65">Per-track preview and status</div>
                {albumMetadataProposals.map(entry => <div key={entry.track_id} className="border-b border-white/[0.06] py-1.5 last:border-0"><div className="text-xs text-white/80">{entry.title} · {entry.curated ? 'Curated' : 'Non-curated'}</div><div className="break-all text-[10px] text-white/40">{entry.path}</div><div className="text-[10px] text-violet-100/70">{entry.proposal.status}{entry.recoveryError ? ' · restore error: ' + entry.recoveryError : ''}</div></div>)}
              </div>}
              {albumMetadataMessage && <p role="status" className="text-xs text-violet-100/80">{albumMetadataMessage}</p>}
              <div className="flex flex-wrap gap-2">
                {albumMetadataProposals.length === 0 && <button type="button" onClick={previewAlbumMetadataPropagation} disabled={albumMetadataBusy || !albumMetadataSelected.length} className="rounded-lg border border-violet-300/30 bg-violet-300/10 px-3 py-2 text-xs text-violet-100 disabled:opacity-50">Preview selected tracks ({albumMetadataSelected.length})</button>}
                {albumMetadataProposals.some(entry => entry.proposal.status === 'pending') && <button type="button" onClick={applyAlbumMetadataPropagation} disabled={albumMetadataBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100 disabled:opacity-50">Apply pending previews</button>}
                {albumMetadataProposals.some(entry => entry.proposal.status === 'applied') && albumMetadataProposals.every(entry => ['applied', 'accepted'].includes(entry.proposal.status)) && <button type="button" onClick={acceptAlbumMetadataPropagation} disabled={albumMetadataBusy} className="rounded-lg border border-emerald-300/30 bg-emerald-300/10 px-3 py-2 text-xs text-emerald-100 disabled:opacity-50">{albumMetadataProposals.some(entry => entry.proposal.status === 'accepted') ? 'Accept remaining changes' : 'Accept all changes'}</button>}
                {albumMetadataProposals.some(entry => entry.proposal.status === 'applied') && <button type="button" onClick={restoreAlbumMetadataPropagation} disabled={albumMetadataBusy} className="rounded-lg border border-amber-300/30 bg-amber-300/10 px-3 py-2 text-xs text-amber-100 disabled:opacity-50">Restore applied originals</button>}
              </div>
            </div>}
            <div><h3 className="mb-2 text-sm font-medium text-white">Tracks</h3><div className="divide-y divide-white/[0.07] rounded-lg border border-white/10">{(detail.tracks || []).map(track => <TrackRow key={track.id} track={track} onOpen={() => openDetail('track', track)} />)}</div></div>
          </div>}
          {detail && activeDetail.kind === 'artist' && <div className="space-y-4">
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2"><DetailField label="Artist" value={detail.item.name} /><DetailField label="Sort name" value={detail.item.sortName} /><DetailField label="MusicBrainz artist ID" value={detail.musicBrainzArtistId} /><DetailField label="Albums" value={detail.item.albumCount} /><DetailField label="Tracks" value={detail.item.trackCount} /></div>
            <div><h3 className="mb-2 text-sm font-medium text-white">Albums</h3><div className="divide-y divide-white/[0.07] rounded-lg border border-white/10">{(detail.albums || []).map(album => <button key={album.id} type="button" onClick={() => openDetail('album', album)} className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-white/[0.05]"><span className="flex min-w-0 items-center gap-3"><ArtworkThumb kind="album" id={album.id} size="h-10 w-10" /><span className="min-w-0"><span className="block truncate text-sm text-white">{album.title}</span><span className="text-xs text-white/45">{album.releaseYear || 'Year unknown'} · {album.trackCount} tracks</span></span></span><span className="text-xs text-white/40">View album</span></button>)}</div></div>
          </div>}
        </div>
      </section>
    </div>}

    {purgeReviewOpen && <div className="fixed inset-0 z-[80] flex items-center justify-center bg-black/85 p-4">
      <section role="alertdialog" aria-modal="true" aria-labelledby="purge-review-title" className="flex max-h-[88vh] w-full max-w-3xl flex-col rounded-2xl border border-red-400/30 bg-[#151817] p-5 shadow-2xl">
        <div className="text-[10px] font-semibold uppercase tracking-[0.18em] text-red-200/70">Permanent library cleanup</div>
        <h2 id="purge-review-title" className="mt-2 text-lg font-semibold text-white">This is everything that will be deleted</h2>
        <p className="mt-2 text-sm text-white/60">All non-curated songs in your library are listed below. Their audio files and catalogue entries will be permanently removed. Empty album folders will be removed; artist folders are retained when they still contain artwork or other files. Deleted song titles and artists remain in history for 30 days.</p>
        <div className="mt-3 flex items-center justify-between gap-3">
          <span className="text-sm font-semibold text-white">{purgeLoading ? 'Loading complete list…' : purgeTracks.length.toLocaleString() + ' songs to delete'}</span>
          <button type="button" onClick={openDeletedHistory} className="text-xs text-white/50 underline decoration-white/20 underline-offset-4 hover:text-white/80">Recently deleted</button>
        </div>
        {purgeError && <p role="alert" className="mt-2 rounded-lg border border-red-300/20 bg-red-300/10 px-3 py-2 text-xs text-red-100">{purgeError}</p>}
        <div className="mt-3 min-h-0 flex-1 overflow-y-auto rounded-lg border border-white/10 bg-black/20">
          {purgeLoading ? <p className="p-5 text-sm text-white/45">Loading every non-curated song…</p> : purgeTracks.length ? purgeTracks.map(track => <div key={track.id} className="flex items-center gap-3 border-b border-white/[0.06] px-3 py-2 last:border-0"><ArtworkThumb kind="track" id={track.id} size="h-10 w-10" /><span className="min-w-0"><span className="block text-sm text-white/85">{track.title}</span><span className="mt-0.5 block text-xs text-white/45">{track.artist || 'Unknown artist'}</span></span></div>) : <p className="p-5 text-sm text-white/45">There are no non-curated songs to purge.</p>}
        </div>
        <div className="mt-4 flex flex-wrap justify-between gap-2">
          <button type="button" onClick={openDeletedHistory} className="rounded-lg border border-white/15 px-3 py-2 text-xs text-white/65 hover:bg-white/10">View deletion history</button>
          <div className="flex gap-2">
            <button type="button" onClick={() => setPurgeReviewOpen(false)} disabled={purgeBusy} className="rounded-lg border border-white/15 px-4 py-2 text-sm text-white/75 hover:bg-white/10">Cancel</button>
            <button type="button" onClick={confirmPurgeNonCurated} disabled={purgeLoading || purgeBusy || !purgeTrackIds.length} className="rounded-lg border border-red-300/40 bg-red-500/80 px-4 py-2 text-sm font-semibold text-white hover:bg-red-500 disabled:cursor-not-allowed disabled:opacity-40">{purgeBusy ? 'Purging…' : 'Permanently purge all ' + purgeTrackIds.length + ' songs'}</button>
          </div>
        </div>
      </section>
    </div>}

    {historyOpen && <div className="fixed inset-0 z-[90] flex items-center justify-center bg-black/85 p-4">
      <section className="flex max-h-[80vh] w-full max-w-xl flex-col rounded-2xl border border-white/15 bg-[#151817] p-5 shadow-2xl">
        <div className="flex items-center justify-between gap-3"><h2 className="text-lg font-semibold text-white">Recently deleted music</h2><button type="button" onClick={() => setHistoryOpen(false)} className="rounded-lg border border-white/15 px-3 py-1.5 text-xs text-white/65">Close</button></div>
        <p className="mt-2 text-xs text-white/45">Only title and artist are retained. Entries expire after 30 days.</p>
        <div className="mt-3 min-h-0 flex-1 overflow-y-auto rounded-lg border border-white/10 bg-black/20">
          {historyLoading ? <p className="p-4 text-sm text-white/45">Loading history…</p> : deletedHistory.length ? deletedHistory.map((entry,index) => <div key={index} className="border-b border-white/[0.06] px-3 py-2 last:border-0"><div className="text-sm text-white/85">{entry.title}</div><div className="mt-0.5 text-xs text-white/45">{entry.artist || 'Unknown artist'}</div><div className="mt-1 text-[10px] text-white/30">Deleted {new Date(entry.deletedAt).toLocaleString()}</div></div>) : <p className="p-4 text-sm text-white/45">No recent deletion history.</p>}
        </div>
      </section>
    </div>}

    {outputExpanded && <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/80 p-4">
      <div className="flex h-[min(85vh,760px)] w-full max-w-[1100px] flex-col rounded-xl border border-white/15 bg-[#151817] p-4 shadow-2xl">
        <div className="mb-3 flex items-center justify-between gap-3">
          <div className="text-sm font-semibold text-white">Music Management output</div>
          <button type="button" onClick={() => setOutputExpanded(false)} className="rounded-full border border-white/20 px-3 py-1.5 text-[11px] text-white/70 hover:text-white">Close</button>
        </div>
        <div ref={outputRef} className="min-h-0 flex-1 overflow-auto rounded-lg bg-[#090b0a] p-3 font-mono text-[11px] leading-relaxed text-white/70">
          {outputLines.length ? outputLines.map((line, index) => <div key={index} className="whitespace-pre-wrap break-words">{line}</div>) : <div className="text-white/35">No output yet.</div>}
        </div>
      </div>
    </div>}

    {deleteConfirmOpen && activeDetail?.kind === 'track' && <div className="fixed inset-0 z-[60] flex items-center justify-center bg-black/85 p-4" onMouseDown={event => { if (event.target === event.currentTarget && !deleteBusy) setDeleteConfirmOpen(false) }}>
      <section role="alertdialog" aria-modal="true" aria-labelledby="delete-track-title" aria-describedby="delete-track-description" className="w-full max-w-lg rounded-2xl border border-red-400/30 bg-[#151817] p-5 shadow-2xl">
        <div className="text-[10px] font-semibold uppercase tracking-[0.18em] text-red-200/70">Permanent action</div>
        <h2 id="delete-track-title" className="mt-2 text-lg font-semibold text-white">Delete this song?</h2>
        <p id="delete-track-description" className="mt-2 text-sm leading-relaxed text-white/65">This will remove the audio file from your personal music library. This cannot be undone from Explo.</p>
        <div className="mt-4 rounded-xl border border-white/10 bg-black/25 p-3">
          <div className="text-sm font-semibold text-white">{activeDetail.data?.item?.title || activeDetail.item?.title || 'Unknown title'}</div>
          <div className="mt-1 text-xs text-white/60">{activeDetail.data?.item?.artistCredit || activeDetail.item?.artistCredit || 'Unknown artist'}</div>
          <div className="mt-1 break-all text-[11px] text-white/40">{activeDetail.data?.item?.relativePath || activeDetail.item?.relativePath || 'Path unavailable'}</div>
        </div>
        <label className="mt-4 flex cursor-pointer items-start gap-3 rounded-xl border border-red-300/20 bg-red-300/[0.06] p-3">
          <input type="checkbox" checked={purgeTrackRecord} onChange={event => setPurgeTrackRecord(event.target.checked)} disabled={deleteBusy} className="mt-0.5 h-4 w-4 accent-red-500" />
          <span>
            <span className="block text-sm font-semibold text-red-100">Also permanently remove this song from Explo's database</span>
            <span className="mt-1 block text-xs leading-relaxed text-red-100/65">Purges the track's catalogue metadata and its saved playlist entries. Unused album and artist records are cleaned up. This cannot erase backups, external service records or unrelated system logs. Leave unchecked to retain the catalogue entry as missing.</span>
          </span>
        </label>
        {deleteError && <p role="alert" className="mt-3 rounded-lg border border-red-300/20 bg-red-300/10 px-3 py-2 text-xs text-red-100">{deleteError}</p>}
        <div className="mt-5 flex flex-wrap justify-end gap-2">
          <button type="button" onClick={() => { setDeleteConfirmOpen(false); setDeleteError('') }} disabled={deleteBusy} className="rounded-lg border border-white/15 px-4 py-2 text-sm text-white/75 hover:bg-white/10 disabled:opacity-40">Cancel</button>
          <button type="button" onClick={confirmTrackDeletion} disabled={deleteBusy} className="rounded-lg border border-red-300/40 bg-red-500/80 px-4 py-2 text-sm font-semibold text-white hover:bg-red-500 disabled:cursor-wait disabled:opacity-50">{deleteBusy ? 'Deleting…' : purgeTrackRecord ? 'Delete song and purge database record' : 'Delete song'}</button>
        </div>
      </section>
    </div>}

  </div>
}


export default function MusicManagement({ enabled = true }) {
  const [section, setSection] = useState('library')
  return <div className='space-y-4 text-white'>
    <nav aria-label='Music Management sections' className='flex items-center gap-5 border-b border-[#292929]'>
      <button type='button' onClick={() => setSection('library')} aria-current={section === 'library' ? 'page' : undefined}
        className={'border-b-2 pb-3 text-[20px] font-bold transition-colors ' + (section === 'library' ? 'border-accent text-white' : 'border-transparent text-[#777] hover:text-white')}>Music Management</button>
      <button type='button' onClick={() => setSection('playlists')} aria-current={section === 'playlists' ? 'page' : undefined}
        className={'border-b-2 pb-3 text-[20px] font-bold transition-colors ' + (section === 'playlists' ? 'border-accent text-white' : 'border-transparent text-[#777] hover:text-white')}>Playlist Management</button>
    </nav>
    {section === 'library' ? <MusicLibraryManagement enabled={enabled} /> : enabled ? <PlaylistManagement /> : <p className='rounded-lg border border-white/10 p-4 text-sm text-white/50'>Playlist Management requires an authenticated personal workspace.</p>}
  </div>
}
