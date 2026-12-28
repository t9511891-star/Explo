let csrfToken = null

// A CSRF token is bound to one authenticated session and must not survive
// logout/login when the same browser tab switches accounts.
export function resetCSRFToken() {
  csrfToken = null
}

function csrfCookieToken() {
  const cookie = document.cookie.split(';').map(value => value.trim()).find(value => value.startsWith('explo_csrf='))
  if (!cookie) return ''
  try { return decodeURIComponent(cookie.slice('explo_csrf='.length)) }
  catch { return cookie.slice('explo_csrf='.length) }
}

async function ensureCSRF() {
  if (csrfToken) return csrfToken

  const res = await fetch('/api/ui/csrf', { credentials: 'include', headers: { Accept: 'application/json' } })
  const body = await res.text()
  if (!res.ok) throw new Error(body || 'Could not obtain a CSRF token (HTTP ' + res.status + ')')

  let data = {}
  if (body.trim()) {
    try {
      data = JSON.parse(body)
    } catch {
      // Persistent sessions also expose the same session-bound token in a
      // readable cookie. This safely recovers when a proxy returns an empty
      // or malformed CSRF response body without weakening server validation.
      data = {}
    }
  }

  csrfToken = typeof data.csrf_token === 'string' && data.csrf_token
    ? data.csrf_token
    : csrfCookieToken()

  if (!csrfToken) {
    throw new Error('The CSRF endpoint returned no usable token. Refresh the page and sign in again; no metadata request was sent.')
  }
  return csrfToken
}

async function apiFetch(url, options = {}) {
  const method = (options.method || 'GET').toUpperCase()

  const headers = new Headers(options.headers || {})

  // Login and first-admin bootstrap are deliberately public endpoints:
  // the server cannot require a session-bound CSRF token before a session
  // exists. Requiring one here made fresh/expired sessions impossible to log
  // in because /api/ui/csrf correctly has no token to return yet.
  const publicAuthBootstrap = url === '/api/ui/login' || url === '/api/ui/setup/first-admin'

  if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method) && !publicAuthBootstrap) {
    const token = await ensureCSRF()
    headers.set('X-CSRF-Token', token)
  }

  return fetch(url, {
    credentials: 'include',
    ...options,
    headers,
  })
}

export async function checkAuth() {
  const res = await fetch('/api/ui/auth/status', { credentials: 'include' })
  // Older builds return an empty body, so tolerate a failed parse.
  const data = await res.json().catch(() => ({}))
  return { authenticated: res.ok, authDisabled: !!data.auth_disabled, role: data.role || '', provisioningState: data.provisioning_state || '', mustChangePassword: !!data.must_change_password }
}

export async function createFirstAdmin(username, password) {
  const form = new URLSearchParams()
  form.append('username', username)
  form.append('password', password)
  const res = await apiFetch('/api/ui/setup/first-admin', {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: form.toString(),
  })
  if (!res.ok) throw new Error(await res.text())
  resetCSRFToken()
}

export async function fetchServerMediaAdmin() {
  const res = await apiFetch('/api/ui/admin/server-media')
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function saveServerMediaAdmin(username, password, clear = false) {
  const res = await apiFetch('/api/ui/admin/server-media', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password, clear }),
  })
  if (!res.ok) throw new Error(await res.text())
}

export async function provisionUserTenant(userId) {
  const res = await apiFetch('/api/ui/admin/users/provision', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ user_id: userId }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function fetchManagedUsers() {
  const res = await apiFetch('/api/ui/admin/users')
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function createManagedUser(username, temporaryPassword) {
  const res = await apiFetch('/api/ui/admin/users', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, temporary_password: temporaryPassword }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function setManagedUserEnabled(userId, enabled) {
  const res = await apiFetch('/api/ui/admin/users/' + encodeURIComponent(userId) + '/enabled', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function login(username, password) {
  const form = new URLSearchParams()
  form.append('username', username)
  form.append('password', password)

  const res = await apiFetch('/api/ui/login', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/x-www-form-urlencoded',
    },
    body: form.toString(),
  })

  if (!res.ok) {
    throw new Error(await res.text())
  }
  // The next mutation must obtain the token associated with the newly
  // authenticated session, never reuse a token cached before login.
  resetCSRFToken()
}

export async function fetchConfig() {
  const res = await apiFetch('/api/ui/config')
  return res.json()
}

export async function saveConfigValues(values, clear = []) {
  const res = await apiFetch('/api/ui/config/values', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ values, clear }),
  })
  if (!res.ok) throw new Error(await res.text())
}

export async function resetConfig() {
  const res = await apiFetch('/api/ui/config/reset', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
}

export async function saveSchedule(id, name, enabled, day, hour, minute) {
  const res = await apiFetch('/api/ui/config/schedules', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id, name, enabled, day, hour, minute }),
  })
  if (!res.ok) throw new Error(await res.text())
}

export async function wizardStep1(user, userToken, playlists, discovery_mode) {
  const res = await apiFetch('/api/ui/wizard/step1', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ user, userToken, playlists, discovery_mode }),
  })
  if (!res.ok) throw new Error(await res.text())
}

export async function wizardStep2(body) {
  const res = await apiFetch('/api/ui/wizard/step2', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new Error(await res.text())
}

export async function wizardStep3(body) {
  const res = await apiFetch('/api/ui/wizard/step3', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new Error(await res.text())
}

export async function saveYoutubeMusicHeaders(headers) {
  const res = await apiFetch('/api/ui/wizard/youtube-music-auth', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ headers }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function browseMetadataRepairLibrary(path = '', recursive = false) {
  const params = new URLSearchParams()
  if (path) params.set('path', path)
  if (recursive) params.set('recursive', 'true')
  const res = await apiFetch('/api/ui/metadata/repair/browse?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not browse the private music folder')
  return res.json()
}

export async function createAlbumArtworkProposal(path, albumPath, artworkPath) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/album-preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, album_path: albumPath, artwork_path: artworkPath }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function createArtistArtworkProposal(path, artistPath, artworkPath) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/artist-preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, artist_path: artistPath, artwork_path: artworkPath }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function createAlbumArtworkURLProposal(path, albumPath, artworkUrl) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/album-preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, album_path: albumPath, artwork_url: artworkUrl }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function fetchBrowse(path) {
  const res = await apiFetch('/api/ui/browse?path=' + encodeURIComponent(path || '/'))
  return res.json()
}

export async function startRun(playlist, download_mode, replace = true) {
  const form = new FormData()
  form.set('playlist', playlist)
  form.set('download_mode', download_mode)
  form.set('replace_playlist', replace ? 'true' : 'false')
  const res = await apiFetch('/api/ui/run', { method: 'POST', body: form })
  if (res.status === 409) throw Object.assign(new Error('already running'), { conflict: true })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function stopRun() {
  const res = await apiFetch('/api/ui/run/stop', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
}

export async function fetchRunStatus() {
  const res = await apiFetch('/api/ui/run/status')
  return res.json()
}

export async function fetchLogs() {
  const res = await apiFetch('/api/ui/logs')
  return res.text()
}



export async function startMusicCatalogReindex() {
  const res = await apiFetch('/api/ui/music/catalog/reindex', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not start catalogue reindex')
  return res.json()
}

export async function fetchMusicCatalogReindexStatus() {
  const res = await apiFetch('/api/ui/music/catalog/reindex')
  if (!res.ok) throw new Error(await res.text() || 'Could not load catalogue reindex status')
  return res.json()
}

export async function fetchMusicCatalog({ view = 'tracks', scope = 'all', search = '', limit = 50, offset = 0 } = {}) {
  const params = new URLSearchParams({ view, scope, search, limit: String(limit), offset: String(offset) })
  const res = await apiFetch('/api/ui/music/catalog?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load music library')
  return res.json()
}

export function musicCatalogArtworkURL(kind, id) {
  return '/api/ui/music/catalog/artwork?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id)
}

export function metadataRepairArtworkURL(path) {
  return '/api/ui/metadata/repair/artwork?path=' + encodeURIComponent(path || '')
}

export async function fetchAlbumRepairCandidates({ limit = 100, offset = 0, search = '', includeVerified = false, verifiedOnly = false } = {}) {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset), search, includeVerified: String(includeVerified), verifiedOnly: String(verifiedOnly) })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/candidates?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load Album Repair candidates')
  return res.json()
}

export async function fetchVerifiedReleaseRepairCandidates({ limit = 100, offset = 0, search = '', includeVerified = false } = {}) {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset), search, includeVerified: String(includeVerified) })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/verified-ledger?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load verified release metadata repair candidates')
  return res.json()
}

export async function runAlbumRepairScan() {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/scan', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not scan Album Repair state')
  return res.json()
}

export async function fetchAlbumRepairGroups({ includeVerified = false } = {}) {
  const params = new URLSearchParams({ includeVerified: String(includeVerified) })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/groups?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load album metadata consistency queue')
  return res.json()
}

export async function fetchAlbumRepairTracks(albumId) {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/tracks?albumId=' + encodeURIComponent(albumId))
  if (!res.ok) throw new Error(await res.text() || 'Could not load tracks for album metadata review')
  return res.json()
}

export async function fetchAlbumNamePreference(albumId) {
  const res = await apiFetch('/api/ui/music/catalog/album-name-preferences?albumId=' + encodeURIComponent(albumId))
  if (!res.ok) throw new Error(await res.text() || 'Could not load preferred album name')
  return res.json()
}

export async function saveAlbumNamePreference(preference) {
  const res = await apiFetch('/api/ui/music/catalog/album-name-preferences', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(preference),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not save preferred album name')
  return res.json()
}

export async function fetchCoverSongCandidates({ search = '', limit = 50, offset = 0, includeVerified = false } = {}) {
  const query = new URLSearchParams({ search, limit: String(limit), offset: String(offset), includeVerified: String(includeVerified) })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/covers?' + query.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load cover-song review queue')
  return res.json()
}

export async function saveCoverSongRelation(relation) {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/covers', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(relation),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not save cover-song relationship')
  return res.json()
}

export async function saveCoverSongVerification(verification) {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/covers/verification', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(verification),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not save cover release verification')
  return res.json()
}

// Independent Covers workflow API. These intentionally own their request
// construction rather than routing through the legacy Covers helpers.
export async function fetchIndependentCoverCandidates({ search = '', limit = 100, offset = 0, includeVerified = true } = {}) {
  const query = new URLSearchParams({ search, limit: String(limit), offset: String(offset), includeVerified: String(includeVerified) })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/covers?' + query.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load the independent Covers queue')
  return res.json()
}

export async function reviewIndependentCoverRelease(trackId, recordingId, releaseId) {
  const params = new URLSearchParams({ trackId: String(trackId), recordingId, releaseId, cover: 'true' })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/release?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not match the original recording to the MusicBrainz release')
  return res.json()
}

export async function previewIndependentCoverMetadata(path, metadata, expectedSHA256) {
  const res = await apiFetch('/api/ui/metadata/repair/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, metadata, expected_sha256: expectedSHA256 }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not prepare cover metadata')
  return res.json()
}

export async function applyIndependentCoverMetadata(proposalId) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(proposalId) + '/apply', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not apply cover metadata')
  return res.json()
}

export async function keepIndependentCoverMetadata(proposalId) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(proposalId) + '/accept', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not finalize cover metadata')
  return res.json()
}

export async function restoreIndependentCoverMetadata(proposalId) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(proposalId) + '/restore', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not restore the original cover file')
  return res.json()
}

export async function persistIndependentCoverRelation(relation) {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/covers', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(relation),
  })
  if (!res.ok) throw new Error(await res.text() || 'Cover file was updated, but its catalogue relationship could not be saved')
  return res.json()
}

export async function fetchAlbumReleaseReview(scopeId, releaseId, trackScoped = false, coverMode = false) {
  const params = new URLSearchParams({ [trackScoped ? 'trackId' : 'albumId']: String(scopeId), releaseId, ...(coverMode ? { cover: 'true' } : {}) })
  const res = await apiFetch('/api/ui/music/catalog/album-repair/release?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not review MusicBrainz release')
  return res.json()
}

export async function recordVerifiedMetadataImprint(scopeId, releaseId, trackScoped = false) {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/verified-metadata-imprinted', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ [trackScoped ? 'trackId' : 'albumId']: scopeId, releaseId }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not reconcile verified metadata file snapshots')
  return res.json()
}

export async function saveAlbumReleaseVerification(scopeId, releaseId, decision, reviewToken = "", albumArtistIDs = "", trackScoped = false) {
  const res = await apiFetch('/api/ui/music/catalog/album-repair/verification', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ [trackScoped ? 'trackId' : 'albumId']: scopeId, releaseId, decision, ...(reviewToken ? { reviewToken } : {}), ...(decision === "verified" && albumArtistIDs ? { albumArtistIds: albumArtistIDs } : {}) }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not save release review decision')
  const body = await res.text()
  return body.trim() ? JSON.parse(body) : { ok: true }
}

export async function fetchMusicCatalogDetail(kind, id) {
  const params = new URLSearchParams({ kind, id: String(id) })
  const res = await apiFetch('/api/ui/music/catalog/detail?' + params.toString())
  if (!res.ok) throw new Error(await res.text() || 'Could not load music details')
  return res.json()
}

export async function deleteMusicCatalogTrack(trackId, purgeFromDatabase = false) {
  const res = await apiFetch('/api/ui/music/catalog/delete', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ trackId, purgeFromDatabase }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not delete track')
  return res.json()
}

export async function fetchMusicCatalogScan() {
  const res = await apiFetch('/api/ui/music/catalog/scan')
  if (!res.ok) throw new Error(await res.text() || 'Could not load scan status')
  return res.json()
}

export async function startMusicCatalogScan() {
  const res = await apiFetch('/api/ui/music/catalog/scan', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not start library scan')
  return res.json()
}


export async function startAndWaitForMusicCatalogScan({ timeoutMs = 10 * 60 * 1000 } = {}) {
  const waitForScan = async scanId => {
    const deadline = Date.now() + timeoutMs
    while (Date.now() < deadline) {
      await new Promise(resolve => window.setTimeout(resolve, 2000))
      const statusResult = await fetchMusicCatalogScan()
      const scan = statusResult.scan
      if (!scan || Number(scan.id) !== scanId) continue
      if (scan.status === 'failed') throw new Error(scan.error || 'The Music Management library scan failed.')
      if (scan.status === 'completed') return scan
    }
    throw new Error('Timed out waiting for the Music Management library scan to finish.')
  }

  let started
  try {
    started = await startMusicCatalogScan()
  } catch (startError) {
    const current = await fetchMusicCatalogScan()
    if (!current.scan || !['queued', 'running'].includes(current.scan.status)) throw startError
    await waitForScan(Number(current.scan.id))
    started = await startMusicCatalogScan()
  }
  const scanId = Number(started.scanId)
  if (!Number.isFinite(scanId) || scanId <= 0) {
    const current = await fetchMusicCatalogScan()
    if (current.scan && ['queued', 'running'].includes(current.scan.status)) return waitForScan(Number(current.scan.id))
    throw new Error('The Music Management library scan could not be started.')
  }
  return waitForScan(scanId)
}




export async function refreshDiscoveryPlaylist(playlist) {
  const form = new FormData()
  form.set('playlist', playlist)
  form.set('download_mode', 'normal')
  form.set('replace_playlist', 'false')
  form.set('discovery_only', 'true')
  const res = await apiFetch('/api/ui/run', { method: 'POST', body: form })
  if (res.status === 409) throw new Error(await res.text())
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function downloadSelectedTracks(playlist, ranks) {
  const res = await apiFetch('/api/ui/run/selected', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ playlist, ranks }),
  })
  if (res.status === 409) throw new Error(await res.text())
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function saveJamPlaylist(playlist, name = '') {
  const res = await apiFetch('/api/ui/playlists/save', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ playlist, name }),
  })
  if (res.status === 409) throw new Error(await res.text())
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function prefetchPlaylists(user, playlists, options = {}) {
  await apiFetch('/api/ui/playlists/prefetch', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ user, playlists, ...options }),
  })
}

export async function logout() {
  await apiFetch('/api/ui/logout', { method: 'POST' })
}

export async function fetchSetupStatus() {
  try {
    const res = await fetch('/api/ui/setup-status')
    if (!res.ok) return null
    return res.json()
  } catch {
    return null
  }
}

export async function fetchCustomPlaylists() {
  const res = await apiFetch('/api/ui/custom-playlists')
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function importCustomPlaylist(url, source, refresh_days) {
  const res = await apiFetch('/api/ui/custom-playlists', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url, source, refresh_days }),
  })
  if (res.status === 409) throw Object.assign(new Error('already imported'), { duplicate: true })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function deleteCustomPlaylist(id, { deleteTracks = false } = {}) {
  const qs = deleteTracks ? '?delete_tracks=true' : ''
  const res = await apiFetch(`/api/ui/custom-playlists/${encodeURIComponent(id)}${qs}`, { method: 'DELETE' })
  if (!res.ok) throw new Error(await res.text())
}

export async function refreshCustomPlaylist(id) {
  const res = await apiFetch(`/api/ui/custom-playlists/${encodeURIComponent(id)}/refresh`, { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function saveDiscoveryService(service) {
  const res = await apiFetch('/api/ui/config/discovery-service', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ service }),
  })
  if (!res.ok) throw new Error(await res.text())
}


export async function saveReplacePlaylist(id, name, replace) {
  const res = await apiFetch('/api/ui/config/replace-playlist', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id, name, replace }),
  })
  if (!res.ok) throw new Error(await res.text())
}


export async function fetchBackgroundArt() {
  try {
    const res = await fetch('/api/ui/background-art')
    if (!res.ok) return null
    const { url } = await res.json()
    return url || null
  } catch {
    return null
  }
}


export async function changePassword(password) {
  const res = await apiFetch('/api/ui/account/password', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ password }),
  })
  if (!res.ok) throw new Error(await res.text())
}


export async function searchMusicTracks(queries) {
  const res = await apiFetch('/api/ui/search', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ queries }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function downloadSearchedTracks(tracks, confirmPotentialMatches = false, allowCoverDownloads = false) {
  // Search results are UI state. Send only the primitive fields accepted by
  // the backend instead of serializing whole result objects (which may gain
  // circular/non-JSON properties as the UI evolves).
  const payloadTracks = tracks.map(track => ({
    videoId: typeof track.videoId === 'string' ? track.videoId : '',
    title: typeof track.title === 'string' ? track.title : '',
    artist: typeof track.artist === 'string' ? track.artist : '',
    mainArtist: typeof track.mainArtist === 'string' ? track.mainArtist : '',
    album: typeof track.album === 'string' ? track.album : '',
    durationMs: Number.isFinite(track.durationMs) ? track.durationMs : 0,
    coverUrl: typeof track.coverUrl === 'string' ? track.coverUrl : '',
    coverPath: typeof track.coverPath === 'string' ? track.coverPath : '',
    titleRomanized: typeof track.titleRomanized === 'string' ? track.titleRomanized : '',
    artistRomanized: typeof track.artistRomanized === 'string' ? track.artistRomanized : '',
    titleSuffix: typeof track.titleSuffix === 'string' ? track.titleSuffix : '',
    titleSuffixType: typeof track.titleSuffixType === 'string' ? track.titleSuffixType : '',
    titleSuffixApproved: track.titleSuffixApproved === true,
    fullTitleOverride: typeof track.fullTitleOverride === 'string' ? track.fullTitleOverride : '',
    filenameOverride: typeof track.filenameOverride === 'string' ? track.filenameOverride : '',
    artistSuffix: typeof track.artistSuffix === 'string' ? track.artistSuffix : '',
    artistSuffixType: typeof track.artistSuffixType === 'string' ? track.artistSuffixType : '',
    artistSuffixApproved: track.artistSuffixApproved === true,
    musicBrainzTrackId: typeof track.musicBrainzTrackId === 'string' ? track.musicBrainzTrackId : '',
  }))
  const res = await apiFetch('/api/ui/run/search', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    // Never serialize arbitrary values (for example a click event) as the confirmation flag.
    body: JSON.stringify({ tracks: payloadTracks, confirmPotentialMatches: confirmPotentialMatches === true, allowCoverDownloads: allowCoverDownloads === true }),
  })
  if (!res.ok) { const body = await res.text(); let payload = null; try { payload = JSON.parse(body) } catch {}; const error = new Error(payload?.error || body || 'Could not start the download.'); if (Array.isArray(payload?.potentialMatches)) error.potentialMatches = payload.potentialMatches; error.requiresCoverDownloadOverride = payload?.requiresCoverDownloadOverride === true; throw error }
  return res.json()
}

export async function downloadTrackFromURL(url, fullTitleOverride = '', metadataOverrides = {}, coverURL = '', confirmPotentialMatches = false, allowCoverDownloads = false) {
  const res = await apiFetch('/api/ui/run/download-url', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url, fullTitleOverride, metadataOverrides, coverUrl: coverURL, confirmPotentialMatches: confirmPotentialMatches === true, allowCoverDownloads: allowCoverDownloads === true }),
  })
  if (!res.ok) {
    const body = await res.text()
    let payload = null
    try { payload = JSON.parse(body) } catch {}
    const error = new Error(payload?.error || body || 'Could not start the URL download.')
    if (Array.isArray(payload?.potentialMatches)) error.potentialMatches = payload.potentialMatches
    error.requiresCoverDownloadOverride = payload?.requiresCoverDownloadOverride === true
    throw error
  }
  return res.json()
}

export async function previewYouTubeMusicPlaylist(url) {
  const res = await apiFetch('/api/ui/run/download-playlist/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not load the YouTube Music playlist')
  return res.json()
}

export async function downloadYouTubeMusicPlaylist(url, videoIds, confirmPotentialMatches = false, allowCoverDownloads = false) {
  const res = await apiFetch('/api/ui/run/download-playlist', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url, videoIds, confirmPotentialMatches: confirmPotentialMatches === true, allowCoverDownloads: allowCoverDownloads === true }),
  })
  if (!res.ok) {
    const body = await res.text()
    let payload = null
    try { payload = JSON.parse(body) } catch {}
    const error = new Error(payload?.error || body || 'Could not start the playlist download')
    if (Array.isArray(payload?.potentialMatches)) error.potentialMatches = payload.potentialMatches
    error.requiresCoverDownloadOverride = payload?.requiresCoverDownloadOverride === true
    throw error
  }
  return res.json()
}

export async function fetchSearchMetadataPreview(track) {
  const res = await apiFetch('/api/ui/search/metadata', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      title: track.title,
      artist: track.mainArtist || track.artist,
      album: track.album || '',
      durationMs: track.durationMs || 0,
    }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function uploadSearchArtwork(file) {
  const form = new FormData()
  form.set('artwork', file)
  const res = await apiFetch('/api/ui/search/artwork', { method: 'POST', body: form })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function startReplayGain() {
  const res = await apiFetch('/api/ui/library/replaygain', { method: 'POST' })
  if (res.status === 409) throw new Error(await res.text())
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


export async function scanLibraryIntegrity() {
  const res = await apiFetch('/api/ui/library/integrity/scan', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function fetchArtistNamePreferences(ids) {
  const unique = [...new Set((ids || []).filter(Boolean).map(id => String(id).toLowerCase()))]
  if (!unique.length) return { preferences: {} }
  const res = await apiFetch('/api/ui/music/catalog/artist-name-preferences?ids=' + encodeURIComponent(unique.join(',')))
  if (!res.ok) throw new Error(await res.text() || 'Could not load preferred artist names')
  return res.json()
}

export async function saveArtistNamePreference(musicBrainzArtistId, preferredName) {
  const res = await apiFetch('/api/ui/music/catalog/artist-name-preferences', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ musicBrainzArtistId, preferredName }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not save preferred artist name')
  return res.json()
}

export async function deleteArtistNamePreference(musicBrainzArtistId) {
  const res = await apiFetch('/api/ui/music/catalog/artist-name-preferences?musicBrainzArtistId=' + encodeURIComponent(musicBrainzArtistId), { method: 'DELETE' })
  if (!res.ok) throw new Error(await res.text() || 'Could not remove preferred artist name')
  return res.json()
}

export async function researchTrackArtistCredits(path, field = '') {
  const res = await apiFetch('/api/ui/metadata/repair/artist-credits/research', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, ...(field ? { field } : {}) }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not research artist credits')
  return res.json()
}

export async function inspectTrackArtistCredits(path) {
  const res = await apiFetch('/api/ui/metadata/repair/artist-credits/inspect', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not inspect artist credits')
  return res.json()
}

export async function autoRomaniseTitle(title) {
  const res = await apiFetch('/api/ui/metadata/repair/auto-romanise', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not automatically romanise title')
  return res.json()
}

export async function suggestTrackRomanisation(path) {
  const res = await apiFetch('/api/ui/metadata/repair/romanisation-suggest', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function suggestTrackMetadataRepair(path) {
  const res = await apiFetch('/api/ui/metadata/repair/suggest', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function getTrackMetadataRepair(id) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(id))
  if (!res.ok) throw new Error(await res.text() || 'Could not reconcile metadata repair state')
  return res.json()
}

export async function applyTrackMetadataRepair(id) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(id) + '/apply', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function applyTrackMetadataRepairBatch(proposalIds) {
  if (!Array.isArray(proposalIds) || proposalIds.length === 0 || proposalIds.length > 500 || proposalIds.some(id => typeof id !== 'string' || !/^[a-f0-9]{32}$/i.test(id)) || new Set(proposalIds).size !== proposalIds.length) {
    throw new Error('Select between 1 and 500 unique metadata proposals')
  }
  const res = await apiFetch('/api/ui/metadata/repair/apply-batch', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ proposal_ids: proposalIds }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not apply metadata batch')
  return res.json()
}

export async function acceptTrackMetadataRepair(id) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(id) + '/accept', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function restoreTrackMetadataRepair(id) {
  const res = await apiFetch('/api/ui/metadata/repair/' + encodeURIComponent(id) + '/restore', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


export async function suggestExistingTrackYTMusicArtwork(path) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/ytmusic-suggest', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


export async function suggestExistingTrackArtwork(path) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/suggest', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function createExistingTrackArtworkProposal(path, artworkPath) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, artwork_path: artworkPath }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


export async function createExistingTrackArtworkURLProposal(path, artworkUrl) {
  const res = await apiFetch('/api/ui/metadata/repair/artwork/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, artwork_url: artworkUrl }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


export async function previewManualTrackMetadataRepair(path, metadata, expectedSHA256 = '') {
  const res = await apiFetch('/api/ui/metadata/repair/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, metadata, ...(expectedSHA256 ? { expected_sha256: expectedSHA256 } : {}) }),
  })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


export async function fetchNonCuratedPurgePreview() {
  const res = await apiFetch('/api/ui/music/catalog/purge-preview')
  if (!res.ok) throw new Error(await res.text() || 'Could not load non-curated music')
  return res.json()
}

export async function purgeNonCuratedMusic(trackIds) {
  const res = await apiFetch('/api/ui/music/catalog/purge-non-curated', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ trackIds }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not purge non-curated music')
  return res.json()
}

export async function fetchDeletedMusicHistory() {
  const res = await apiFetch('/api/ui/music/catalog/deleted-history')
  if (!res.ok) throw new Error(await res.text() || 'Could not load deleted music history')
  return res.json()
}

export async function curateMusicTrack(trackId) {
  const res = await apiFetch('/api/ui/music/catalog/curate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ trackId }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not curate this track')
  return res.json()
}

export async function uncurateMusicTrack(trackId) {
  const res = await apiFetch('/api/ui/music/catalog/uncurate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ trackId }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not remove curation from this track')
  return res.json()
}


export async function scanMusicFolderRepair() {
  const res = await apiFetch('/api/ui/metadata/repair/folders/scan', { method: 'POST' })
  if (!res.ok) throw new Error(await res.text() || 'Could not scan folder structure')
  return res.json()
}

export async function applyMusicFolderRepair(planId, operationIds, confirmStaleAlbumOwnerReconciliation = false) {
  // Keep the request payload deliberately primitive. A malformed/circular
  // value from UI state must be reported here, not leak into JSON.stringify
  // as the unhelpful browser error "cyclic object value".
  if (typeof planId !== 'string' || !/^[a-f0-9]{32}$/.test(planId)) {
    throw new Error('Folder repair plan is invalid or expired. Rescan before applying; no files were moved.')
  }
  if (!Array.isArray(operationIds) || operationIds.length === 0 || operationIds.some(id => typeof id !== 'string' || !/^[a-f0-9]{32}$/.test(id))) {
    throw new Error('Folder repair selection contains an invalid operation ID. Rescan and select the operation again; no files were moved.')
  }
  const payload = {
    plan_id: planId,
    operation_ids: [...operationIds],
    confirm_stale_album_owner_reconciliation: confirmStaleAlbumOwnerReconciliation === true,
  }
  const res = await apiFetch('/api/ui/metadata/repair/folders/apply', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  if (!res.ok) {
    const body = await res.text()
    try {
      const detail = JSON.parse(body)
      if (detail.requiresStaleAlbumOwnerReconciliationConfirmation) return detail
    } catch {}
    throw new Error(body || 'Could not apply folder repairs')
  }
  return res.json()
}

export function musicFolderRepairArtworkURL(path) {
  return '/api/ui/metadata/repair/folders/artwork?path=' + encodeURIComponent(path)
}

export async function fetchDuplicateArtistIdentities() {
  const res = await apiFetch('/api/ui/music/catalog/artist-duplicates')
  if (!res.ok) throw new Error(await res.text() || 'Could not load duplicate artist identities')
  return res.json()
}

export async function reconcileDuplicateArtistIdentity(sourceArtistId, canonicalArtistId) {
  const res = await apiFetch('/api/ui/music/catalog/artist-duplicates/reconcile', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ sourceArtistId, canonicalArtistId, confirm: true }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not reconcile artist identity')
  return res.json()
}

export async function fetchDuplicateAlbumIdentities() {
  const res = await apiFetch('/api/ui/music/catalog/album-duplicates')
  if (!res.ok) throw new Error(await res.text() || 'Could not load duplicate album identities')
  return res.json()
}

export async function reconcileDuplicateAlbumIdentity(sourceAlbumId, canonicalAlbumId) {
  const res = await apiFetch('/api/ui/music/catalog/album-duplicates/reconcile', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ sourceAlbumId, canonicalAlbumId, confirm: true }),
  })
  if (!res.ok) throw new Error(await res.text() || 'Could not reconcile album identity')
  return res.json()
}

export async function fetchAlbumMetadataTargets(albumId) {
  const res = await apiFetch('/api/ui/music/catalog/album-metadata-targets?album_id=' + encodeURIComponent(albumId))
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}


// Navidrome-backed playlist management. Song IDs are always Subsonic IDs returned by Navidrome.
export async function fetchNavidromePlaylists() {
  const res = await apiFetch('/api/ui/navidrome/playlists')
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function fetchNavidromePlaylist(id) {
  const res = await apiFetch('/api/ui/navidrome/playlists/' + encodeURIComponent(id))
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function searchNavidromeLibrary(query) {
  const res = await apiFetch('/api/ui/navidrome/search?q=' + encodeURIComponent(query))
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function createNavidromePlaylist(name, songIds = []) {
  const res = await apiFetch('/api/ui/navidrome/playlists', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name, song_ids: songIds }) })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function updateNavidromePlaylist(id, changes) {
  const res = await apiFetch('/api/ui/navidrome/playlists/' + encodeURIComponent(id), { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(changes) })
  if (!res.ok) throw new Error(await res.text())
  return res.json()
}

export async function deleteNavidromePlaylist(id) {
  const res = await apiFetch('/api/ui/navidrome/playlists/' + encodeURIComponent(id), { method: 'DELETE' })
  if (!res.ok) throw new Error(await res.text())
}
