/**
 * Wizard.jsx
 *
 * Four-stage setup wizard. Owns all state and calls wizardStep1/2/3 to save
 * each step. Step components (Step1, Step2, Step3) are defined in this file —
 * they receive fields + setField from the Wizard component.
 *
 * Receives existing config/envSources from App to pre-populate fields.
 */

import { useState } from 'react'
import { wizardStep1, wizardStep2, wizardStep3, prefetchPlaylists, saveYoutubeMusicHeaders } from '../lib/api'
import { ToggleRow } from './ui/Toggle'
import { DirInput } from './ui/DirInput'
import { TextField } from './ui/common'

const inputCls = 'w-full bg-surface border border-ui-border text-white rounded-[6px] px-3 py-2.5 text-[15px] outline-none focus:border-accent disabled:opacity-45 disabled:cursor-not-allowed transition-colors'

const NextBtn = ({ onClick, disabled, saving, label = 'Next →' }) => (
  <button
    onClick={onClick}
    disabled={disabled || saving}
    className="bg-accent text-white rounded-[6px] px-6 py-2.5 text-[14px] border-none cursor-pointer hover:opacity-85 disabled:opacity-40 disabled:cursor-not-allowed transition-opacity"
  >
    {saving ? "Saving…" : label}
  </button>
);

const BackBtn = ({ onClick }) => (
  <button
    onClick={onClick}
    className="bg-transparent border border-ui-border text-muted rounded-[6px] px-5 py-2.5 text-[14px] cursor-pointer hover:border-white hover:text-white transition-colors mr-auto"
  >
    ← Back
  </button>
);

function SetupGuideModal({ title, onClose, children }) {
  return (
    <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/75 p-4" role="presentation" onMouseDown={e => { if (e.target === e.currentTarget) onClose() }}>
      <section role="dialog" aria-modal="true" aria-label={title} className="w-full max-w-[560px] max-h-[85vh] overflow-y-auto rounded-xl border border-ui-border bg-surface p-5 shadow-2xl">
        <div className="flex items-start justify-between gap-4 mb-4">
          <h2 className="text-[17px] font-semibold text-white">{title}</h2>
          <button type="button" onClick={onClose} className="text-[12px] text-muted hover:text-white">Close</button>
        </div>
        <div className="text-[13px] text-muted leading-relaxed space-y-3">{children}</div>
      </section>
    </div>
  )
}

// ── Step 1: Discovery ─────────────────────────────────────────────────────────
// Collects the ListenBrainz username, discovery mode (playlist vs API), and
// which playlists the user wants to enable on a schedule.

const PLAYLISTS = [
  { value: 'weekly-exploration', name: 'Weekly Exploration', desc: '~50 tracks · refreshes every Tuesday' },
  { value: 'weekly-jams',        name: 'Weekly Jams',        desc: '~25 tracks · refreshes every Monday' },
  { value: 'daily-jams',         name: 'Daily Jams',         desc: '~25 tracks · refreshes daily' },
  { value: 'fresh-releases',     name: 'Fresh Releases',     desc: 'new albums from artists you listen to · refreshes every Wednesday' },
];

function Step1({ fields, setField, envSources, tokenConfigured, onNext, saving }) {
  const [showGuide, setShowGuide] = useState(false)
  const { user, userToken, discoveryMode, checked } = fields
  const isLocked = key => envSources[key] === 'env'
  const valid = user.trim() === ''
    ? true
    : (userToken.trim() !== '' || tokenConfigured)

  return (
    <div>
      <div className="text-[11px] text-muted uppercase tracking-[1px] mb-7">Step 1 of 4 — Discovery</div>
      <p className="text-[13px] text-muted mb-7 leading-relaxed">
        ListenBrainz is optional. Add your username and token to enable its recommendations, or leave the username blank to skip it for now.
      </p>

      <div className="flex flex-col gap-5">
        <TextField label="ListenBrainz username" labelFor="lb-user"
          hint={<>Don't have an account?{' '}<a href="https://listenbrainz.org" target="_blank" rel="noreferrer" className="text-accent">Sign up free.</a></>}>
          <input id="lb-user" type="text" className={inputCls} placeholder="e.g. musiclover42"
            autoComplete="off" spellCheck={false} value={user} onChange={e => setField('user', e.target.value)}
            disabled={isLocked('LISTENBRAINZ_USER')} />
        </TextField>

        <TextField label="ListenBrainz user token" labelFor="lb-user-token"
          hint={<span className="flex items-center justify-between gap-3"><span>Your username and user token are different. Leave this blank to keep an already-saved token.</span><button type="button" onClick={() => setShowGuide(true)} className="shrink-0 text-[11px] text-accent underline underline-offset-2">Setup guide</button></span>}>
          <input id="lb-user-token" type="password" className={inputCls}
            autoComplete="new-password" spellCheck={false} value={userToken} onChange={e => setField('userToken', e.target.value)}
            placeholder={tokenConfigured ? "Saved token — leave blank to keep it" : "Paste your ListenBrainz user token"}
            disabled={isLocked('LISTENBRAINZ_USER_TOKEN')} />
        </TextField>
        {showGuide && (
          <SetupGuideModal title="Find your ListenBrainz user token" onClose={() => setShowGuide(false)}>
            <ol className="list-decimal pl-5 space-y-2">
              <li>Sign in to <a className="text-accent underline" href="https://listenbrainz.org/settings/" target="_blank" rel="noreferrer">ListenBrainz settings</a>.</li>
              <li>Find the section labelled <strong className="text-white">User token</strong>.</li>
              <li>Copy the token and paste it into the token field in Explo.</li>
              <li>Your ListenBrainz username is the account name you use to sign in. It is not the token.</li>
            </ol>
            <p className="text-danger">Treat the token like a password. Do not share it or post it publicly.</p>
          </SetupGuideModal>
        )}

        <div className="flex flex-col gap-2">
          <label className="text-[13px] font-medium text-muted">Discovery mode</label>
          <div className="grid grid-cols-2 gap-2">
            {[
              { value: 'playlist', name: 'Playlist', desc: 'Pulls tracks from your ListenBrainz playlists on a schedule. Best once you have some listening history.' },
              { value: 'api',      name: 'API',      desc: '~25 tracks generated on demand. Use this if your ListenBrainz account is new or testing your setup.' },
            ].map(m => (
              <button
                key={m.value}
                onClick={() => setField("discoveryMode", m.value)}
                className={`text-left flex flex-col gap-[5px] px-4 py-3.5 bg-surface border rounded-[6px] cursor-pointer transition-colors
                  ${discoveryMode === m.value ? "border-accent" : "border-ui-border hover:border-[#404040]"}`}
              >
                <span className={`text-[13px] font-semibold ${discoveryMode === m.value ? 'text-accent' : 'text-white'}`}>{m.name}</span>
                <span className="text-[12px] text-muted leading-relaxed">{m.desc}</span>
              </button>
            ))}
          </div>
        </div>

        {discoveryMode === "playlist" && (
          <div className="flex flex-col gap-2">
            <label className="text-[13px] font-medium text-muted">Which playlists should run on a schedule?</label>
            <div className="flex flex-col gap-0.5">
              {PLAYLISTS.map((p) => (
                <ToggleRow
                  key={p.value}
                  checked={checked[p.value]}
                  onChange={v => setField('checked', { ...checked, [p.value]: v })}
                  name={p.name}
                  desc={p.desc}
                />
              ))}
            </div>
          </div>
        )}
      </div>

      <div className="mt-8 flex justify-end">
        <NextBtn onClick={onNext} disabled={!valid} saving={saving} />
      </div>
    </div>
  );
}

// ── Step 2: Media System ──────────────────────────────────────────────────────
// Collects the media server type and its credentials. Fields shown/hidden
// conditionally based on which system is selected.
function SegmentedControl({ value, onChange, options }) {
  return (
    <div className="flex rounded-[6px] border border-ui-border bg-surface overflow-hidden">
      {options.map((opt) => (
        <button
          key={opt.value}
          type="button"
          onClick={() => onChange(opt.value)}
          className={`flex-1 px-4 py-2.5 border text-[13px] rounded-[6px] font-medium transition-colors
            ${value === opt.value ? "border-accent text-accent" : "border-ui-border text-white hover:border-[#404040]"}`}
        >
          {opt.label}
        </button>
      ))}
    </div>
  );
}

const SYSTEMS = [
  { value: "jellyfin", name: "Jellyfin" },
  { value: "emby", name: "Emby" },
  { value: "plex", name: "Plex" },
  { value: "subsonic", name: "Navidrome / Subsonic" },
  { value: "mpd", name: "MPD" },
];

function AdminCredentialsPanel({
  system, adminCredentials, setField, adminAuthMethod, adminApiKey,
  adminSystemUsername, adminSystemPassword,
}) {
  const isSubsonic = system === "subsonic"
  return (
    <div className="border border-ui-border rounded-[6px] p-4 bg-surface">
      <label className="flex items-start gap-3 cursor-pointer">
        <input
          type="checkbox"
          checked={adminCredentials}
          onChange={(e) => setField("adminCredentials", e.target.checked)}
          className="mt-[2px] accent-accent"
        />
        <div>
          <div className="text-[14px] font-medium text-white">Add Administrator Credentials</div>
          <div className="text-[12px] text-muted mt-1">
            {isSubsonic
              ? "Optional. Needed to trigger Navidrome library scans after downloads when your personal account is not an administrator."
              : "Optional. Used for administrative actions such as creating playlists for other users."}
          </div>
        </div>
      </label>
      <Collapse open={adminCredentials}>
        {!isSubsonic && (
          <SegmentedControl
            value={adminAuthMethod}
            onChange={(v) => setField("adminAuthMethod", v)}
            options={[
              { value: "password", label: "Username & Password" },
              { value: "apikey", label: "API Key" },
            ]}
          />
        )}
        {!isSubsonic && adminAuthMethod === "apikey" ? (
          <TextField label="Administrator API Key">
            <input
              type="password"
              className={inputCls}
              value={adminApiKey}
              onChange={(e) => setField("adminApiKey", e.target.value)}
            />
          </TextField>
        ) : (
          <>
            <TextField label="Administrator Username">
              <input
                type="text"
                className={inputCls}
                value={adminSystemUsername}
                onChange={(e) => setField("adminSystemUsername", e.target.value)}
              />
            </TextField>
            <TextField label="Administrator Password">
              <input
                type="password"
                className={inputCls}
                value={adminSystemPassword}
                onChange={(e) => setField("adminSystemPassword", e.target.value)}
              />
            </TextField>
          </>
        )}
      </Collapse>
    </div>
  )
}

const API_KEY_SYSTEMS = ["emby", "plex"];
const ADMIN_SYSTEMS = ["emby", "plex", "subsonic"];

function Step2({ fields, setField, envSources, secretConfigured, tenantMode, onBack, onNext, saving }) {
  const {
    system,
    systemUrl,
    authMethod,
    apiKey,
    libraryName,
    systemUsername,
    systemPassword,
    adminAuthMethod,
    adminApiKey,
    adminCredentials,
    adminSystemUsername,
    adminSystemPassword,
    playlistDir,
    sleepMinutes,
    publicPlaylist,
  } = fields;
  const isLocked = (key) => envSources[key] === "env";

  const urlPlaceholder = () => {
    const ports = { jellyfin: '8096', emby: '8096', plex: '32400', subsonic: '4533' }
    return `e.g. http://192.168.1.100:${ports[system] || '8096'}`
  }

  const effectiveAdminAuthMethod = system === "subsonic" ? "password" : adminAuthMethod
  const valid = () => {
    if (!system) return !tenantMode;
    if (system === "mpd") return tenantMode || playlistDir.trim() !== "";
    if (!systemUrl.trim()) return false;
    if (API_KEY_SYSTEMS.includes(system)) {
      if (authMethod === "apikey" && !apiKey.trim() && !secretConfigured.API_KEY) return false;
      if (authMethod === "password" && (!systemUsername.trim() || (!systemPassword.trim() && !secretConfigured.SYSTEM_PASSWORD))) return false;
    }
    if (system === "jellyfin" && (!systemUsername.trim() || (!apiKey.trim() && !secretConfigured.API_KEY))) return false;
    if (system === "subsonic" && (!systemUsername.trim() || (!systemPassword.trim() && !secretConfigured.SYSTEM_PASSWORD))) return false;
    if (adminCredentials && ADMIN_SYSTEMS.includes(system)) {
      if (effectiveAdminAuthMethod == "apikey" && !adminApiKey?.trim() && !secretConfigured.ADMIN_API_KEY) return false;
      if (effectiveAdminAuthMethod == "password" && (!adminSystemUsername?.trim() || (!adminSystemPassword?.trim() && !secretConfigured.ADMIN_SYSTEM_PASSWORD))) return false;
    }

    return true;
  };

  return (
    <div>
      <div className="text-[11px] text-muted uppercase tracking-[1px] mb-7">Step 2 of 4 — Media System</div>
      <p className="text-[13px] text-muted mb-7 leading-relaxed">
        {tenantMode
          ? "A media server connection is required for your account so Explo can match tracks, refresh your library and manage playlists. Navidrome / Subsonic is selected by default."
          : "Connect a media server if you want Explo to add tracks and create playlists automatically. You can also configure it later in Settings."}
      </p>

      <div className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <label className="text-[13px] font-medium text-muted">Which media system do you use?</label>
          <div className="grid grid-cols-3 gap-2">
            {SYSTEMS.map((s) => (
              <button
                key={s.value}
                onClick={() => {
                  setField("system", s.value)
                  if (s.value === "subsonic") {
                    setField("authMethod", "password")
                    setField("adminAuthMethod", "password")
                  }
                  if (!ADMIN_SYSTEMS.includes(s.value)) {
                    setField("adminCredentials", false)
                  }
                }}
                className={`text-[14px] font-medium px-3 py-[18px] text-center bg-surface border rounded-[6px] ${isLocked("EXPLO_SYSTEM") ? "cursor-not-allowed" : "cursor-pointer"} transition-colors
                  ${system === s.value ? "border-accent text-accent" : "border-ui-border text-white hover:border-[#404040]"}`}
                disabled={isLocked("EXPLO_SYSTEM")}
              >
                {s.name}
              </button>
            ))}
          </div>
        </div>

        {system && system !== "mpd" && (
          <TextField label="Server URL">
            <input type="text" className={inputCls} value={systemUrl} onChange={e => setField('systemUrl', e.target.value)}
              placeholder={urlPlaceholder()} disabled={isLocked('SYSTEM_URL')} />
          </TextField>
        )}
        {system && system == "jellyfin" && (
          <>
            <TextField label="API Key">
              <input
                type="password"
                className={inputCls}
                value={apiKey}
                onChange={(e) => setField("apiKey", e.target.value)}
                autoComplete="off"
                spellCheck={false}
                disabled={isLocked("API_KEY")}
              />
            </TextField>
            <TextField label="System Username">
              <input
                type="text"
                className={inputCls}
                value={systemUsername}
                onChange={(e) => setField("systemUsername", e.target.value)}
                autoComplete="off"
                spellCheck={false}
                disabled={isLocked("SYSTEM_USERNAME")}
              />
            </TextField>
            <TextField label="Library Name">
              <input
                type="text"
                className={inputCls}
                value={libraryName}
                onChange={(e) => setField("libraryName", e.target.value)}
                placeholder="e.g. Music"
                disabled={isLocked("LIBRARY_NAME")}
              />
            </TextField>
          </>
        )}
        {API_KEY_SYSTEMS.includes(system) && (
          <>
            <TextField
              label="Authentication Method"
              hint="Choose how Explo should authenticate."
            >
              <SegmentedControl
                value={authMethod || "password"}
                onChange={(v) => setField("authMethod", v)}
                options={[
                  {
                    value: "password",
                    label: "Username & Password",
                  },
                  {
                    value: "apikey",
                    label: "API Key",
                  },
                ]}
              />
            </TextField>

            {authMethod === "apikey" ? (
              <TextField label="API Key">
                <input
                  type="password"
                  className={inputCls}
                  value={apiKey}
                  onChange={(e) => setField("apiKey", e.target.value)}
                  autoComplete="off"
                  spellCheck={false}
                  disabled={isLocked("API_KEY")}
                />
              </TextField>
            ) : (
              <>
                <TextField label="Username">
                  <input
                    type="text"
                    className={inputCls}
                    value={systemUsername}
                    onChange={(e) => setField("systemUsername", e.target.value)}
                    disabled={isLocked("SYSTEM_USERNAME")}
                  />
                </TextField>

                <TextField label="Password">
                  <input
                    type="password"
                    className={inputCls}
                    value={systemPassword}
                    onChange={(e) => setField("systemPassword", e.target.value)}
                    disabled={isLocked("SYSTEM_PASSWORD")}
                  />
                </TextField>
              </>
            )}
            <TextField label="Library Name">
              <input
                type="text"
                className={inputCls}
                value={libraryName}
                onChange={(e) => setField("libraryName", e.target.value)}
                placeholder="e.g. Music"
                disabled={isLocked("LIBRARY_NAME")}
              />
            </TextField>
          </>
        )}

        {ADMIN_SYSTEMS.includes(system) && (
          <AdminCredentialsPanel
            system={system}
            adminCredentials={adminCredentials}
            setField={setField}
            adminAuthMethod={adminAuthMethod}
            adminApiKey={adminApiKey}
            adminSystemUsername={adminSystemUsername}
            adminSystemPassword={adminSystemPassword}
          />
        )}

        {system === "subsonic" && (
          <>
            <TextField label="Username">
               <input type="text" className={inputCls} value={systemUsername} onChange={e => setField('systemUsername', e.target.value)}
                autoComplete="off" disabled={isLocked('SYSTEM_USERNAME')} />
            </TextField>
            <TextField label="Password">
              <input type="password" className={inputCls} value={systemPassword} onChange={e => setField('systemPassword', e.target.value)}
                disabled={isLocked('SYSTEM_PASSWORD')} />
            </TextField>
          </>
        )}

        {system === 'mpd' && !tenantMode && (
          <TextField label="Playlist directory" hint="Explo writes .m3u files here — MPD reads them as playlists.">
            <DirInput value={playlistDir} onChange={v => setField('playlistDir', v)} disabled={isLocked('PLAYLIST_DIR')}
              placeholder="e.g. /var/lib/mpd/playlists" />
          </TextField>
        )}

        {API_KEY_SYSTEMS.includes(system) && (
          <TextField label="Library scan wait"
            hint="Minutes Explo waits after triggering a library scan before creating playlists. Default: 2.">
            <input type="text" inputMode="numeric" className={inputCls} style={{ width: 80 }}
              value={sleepMinutes} onChange={e => setField('sleepMinutes', e.target.value)}
              placeholder="2" disabled={isLocked('SLEEP')} />
          </TextField>
        )}

        {system === "subsonic" && (
          <ToggleRow
            checked={publicPlaylist}
            onChange={(v) => setField("publicPlaylist", v)}
            disabled={isLocked("PUBLIC_PLAYLIST")}
            name="Public playlists"
            desc="Make playlists visible to all users on the server"
          />
        )}
      </div>

      <div className="mt-8 flex">
        <BackBtn onClick={onBack} />
        <NextBtn onClick={onNext} disabled={!valid()} saving={saving} />
      </div>
    </div>
  );
}

function Collapse({ open, children }) {
  return (
    <div style={{
      display: 'grid',
      gridTemplateRows: open ? '1fr' : '0fr',
      transition: 'grid-template-rows 220ms ease-out',
    }}>
      <div className={`overflow-hidden min-h-0 transition-opacity duration-200 ${open ? 'opacity-100 delay-75' : 'opacity-0'}`}>
        {children}
      </div>
    </div>
  );
}

// ── Step 3: Downloader ────────────────────────────────────────────────────────
// Collects download service selection (YouTube, Slskd, Lidarr) and their respective
// credentials, download directory, and file format preferences.

const DL_PRIORITIES = {
  youtube: 0,
  slskd: 1,
  lidarr: 2,
};

const DL_NAMES = {
  youtube: "YouTube",
  slskd: "Slskd (Soulseek)",
  lidarr: "Lidarr",
};

const rankDownloaders = (services) =>
  [...services].sort(
    (a, b) => (DL_PRIORITIES[b] ?? -1) - (DL_PRIORITIES[a] ?? -1)
  );

function Step3({ fields, setField, envSources, tenantMode, browserAuthConfigured, onAuthConfigured, youtubeApiKeyConfigured, secretConfigured, onBack, onFinish, saving }) {
  const [showGuide, setShowGuide] = useState(false)
  const [browserHeaders, setBrowserHeaders] = useState('')
  const [authConfigured, setAuthConfigured] = useState(browserAuthConfigured)
  const [authSaving, setAuthSaving] = useState(false)
  const [authError, setAuthError] = useState('')
  const {
    downloadDir,
    dlServices,
    youtubeApiKey,
    trackExtension,
    filterList,
    slskdUrl,
    slskdApiKey,
    lidarrUrl,
    lidarrApiKey,
    lidarrRootFolder,
    extensions,
  } = fields;
  const isLocked = (key) => envSources[key] === "env";

  const valid = () => {
    if (dlServices.includes("slskd") && (!slskdUrl.trim() || (!slskdApiKey.trim() && !secretConfigured.SLSKD_API_KEY))) return false;
    if (dlServices.includes("lidarr") && (!lidarrUrl.trim() || (!lidarrApiKey.trim() && !secretConfigured.LIDARR_API_KEY))) return false;
    if (dlServices.includes("youtube") && !youtubeApiKey.trim() && !youtubeApiKeyConfigured && !authConfigured) return false;
    return true;
  };

  async function saveBrowserHeaders() {
    setAuthSaving(true)
    setAuthError('')
    try {
      await saveYoutubeMusicHeaders(browserHeaders)
      setAuthConfigured(true)
      onAuthConfigured?.()
      setBrowserHeaders('')
    } catch (error) {
      setAuthError(error.message || 'Could not configure YouTube Music authentication.')
    } finally {
      setAuthSaving(false)
    }
  }

  const isEnabled = (service) => dlServices.includes(service)
  const toggleService = (service, enabled) => {
    if (enabled) {
      setField("dlServices", [...dlServices, service]);
    } else {
      setField(
        "dlServices",
        dlServices.filter(s => s !== service)
      );
    }
  };
  const rankedServices = rankDownloaders(dlServices);

  return (
    <div>
      <div className="text-[11px] text-muted uppercase tracking-[1px] mb-7">Step 3 of 4 — Download providers</div>
      <p className="text-[13px] text-muted mb-7 leading-relaxed">
        Services Explo can use to request tracks. Enable what you have access to, or skip this step and add a provider later in Settings.
      </p>
    <div className="mb-5">
      {rankedServices.length > 1 && (
        <div className="text-[11px] text-muted mt-1">
          Order: {rankedServices.map((service, i) => (
            <span key={service}>
              {i > 0 && " → "}
              {DL_NAMES[service]}
            </span>
          ))}
          <p>This can be changed in settings later</p>
        </div>
        )}
    </div>

      <div className="flex flex-col gap-6">
        {/* YouTube section */}
        <div className="flex flex-col gap-4">
          <ToggleRow
            checked={isEnabled("youtube")}
            onChange={v => toggleService("youtube", v)}
            name="YouTube"
            desc="Downloads via yt-dlp · falls back to ytmusicapi if no API key is set"
          />
          <Collapse open={isEnabled("youtube")}>
            <div className="flex flex-col gap-4 pl-4 border-l border-ui-border ml-1 pb-1">
              <TextField label={<>YouTube API Key <span className="font-normal opacity-50">(optional)</span></>}
                hint={<>If set, uses the official YouTube Data API. Otherwise falls back to <strong>ytmusicapi</strong>.{' '}
                  <a href="https://console.cloud.google.com/apis/library/youtube.googleapis.com" target="_blank" rel="noreferrer" className="text-accent">Get an API key.</a></>}>
                <input type="password" className={inputCls} value={youtubeApiKey} onChange={e => setField('youtubeApiKey', e.target.value)}
                  autoComplete="off" spellCheck={false} placeholder={youtubeApiKeyConfigured ? "Saved API key — leave blank to keep it" : "AIza…"} disabled={isLocked('YOUTUBE_API_KEY')} />
              </TextField>

              <TextField label="Track format"
                hint={<>File format yt-dlp converts to. Default is <strong>mp3</strong></>}>
                <input type="text" className={inputCls} value={trackExtension} onChange={e => setField('trackExtension', e.target.value)}
                  placeholder="mp3" autoComplete="off" spellCheck={false} disabled={isLocked('TRACK_EXTENSION')} />
              </TextField>
              <TextField label="Exclude keywords"
                hint="Comma-separated keywords to skip in YouTube results. Leave blank to use the defaults shown.">
                <input type="text" className={inputCls} value={filterList} onChange={e => setField('filterList', e.target.value)}
                  placeholder="live,remix,instrumental,extended,clean,acapella" autoComplete="off" spellCheck={false} disabled={isLocked('FILTER_LIST')} />
              </TextField>
              {!tenantMode && (<TextField label="Download directory"
                hint="Custom download directory. Leave blank to use the default (recommended when running in a container).">
                <DirInput value={downloadDir} onChange={v => setField('downloadDir', v)} disabled={isLocked('DOWNLOAD_DIR')}
                  placeholder="/data/" />
              </TextField>)}
</div>
          </Collapse>
              <div className="rounded-lg border border-ui-border bg-surface p-3 flex flex-col gap-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <div className="text-[13px] font-medium text-white">YouTube Music browser connection</div>
                    <div className="text-[11px] text-muted mt-1">{authConfigured ? 'Browser authentication is saved privately for this account.' : 'Needed for YouTube Music discovery and for the ytmusicapi search fallback when no Data API key is configured.'}</div>
                  </div>
                  <button type="button" onClick={() => setShowGuide(true)} className="shrink-0 text-[11px] text-accent underline underline-offset-2">Setup guide</button>
                </div>
                <label className="text-[11px] text-muted" htmlFor="ytmusic-headers">Copied POST /browse request headers</label>
                <textarea id="ytmusic-headers" rows={5} value={browserHeaders} onChange={e => setBrowserHeaders(e.target.value)}
                  placeholder="Paste the copied Request Headers here…" autoComplete="off" spellCheck={false}
                  className={inputCls + ' resize-y text-[12px] font-mono'} />
                <div className="flex items-center gap-3 flex-wrap">
                  <button type="button" onClick={saveBrowserHeaders} disabled={authSaving || !browserHeaders.trim()}
                    className="rounded-full bg-accent text-black px-4 py-2 text-[11px] font-bold disabled:opacity-40">
                    {authSaving ? 'Connecting…' : authConfigured ? 'Update connection' : 'Save connection'}
                  </button>
                  {authConfigured && <span className="text-[11px] text-accent">Connected</span>}
                </div>
                {authError && <p className="text-[11px] text-danger">{authError}</p>}
                <p className="text-[11px] text-muted">These headers contain private session credentials. Explo stores them in your private account configuration and never displays them again.</p>
              </div>
              {showGuide && (
                <SetupGuideModal title="Get YouTube Music browser headers" onClose={() => setShowGuide(false)}>
                  <ol className="list-decimal pl-5 space-y-2">
                    <li>Open <a className="text-accent underline" href="https://music.youtube.com" target="_blank" rel="noreferrer">music.youtube.com</a> in Firefox (recommended), Chrome or Edge and sign in.</li>
                    <li>Open Developer Tools (usually F12) and select the <strong className="text-white">Network</strong> tab. Enable recording if it is paused.</li>
                    <li>Filter requests by <code className="text-white">browse</code>. Open your Library or navigate within YouTube Music to trigger a request.</li>
                    <li>Find a successful <strong className="text-white">POST</strong> request to <code className="text-white">music.youtube.com</code> whose path contains <code className="text-white">/browse</code>.</li>
                    <li><strong className="text-white">Firefox:</strong> right-click that request and choose <strong className="text-white">Copy → Copy Request Headers</strong>.</li>
                    <li><strong className="text-white">Chrome / Edge:</strong> select the request and copy the contents under <strong className="text-white">Request Headers</strong> in the Headers panel.</li>
                    <li>Return to Explo, paste the headers into the field, and select <strong className="text-white">Save connection</strong>.</li>
                  </ol>
                  <p>The copied headers must include <code className="text-white">authorization</code> and <code className="text-white">cookie</code>. Only paste them into your authenticated Explo instance. Do not share them, send them to anyone, or post them publicly. They grant access to your signed-in session. Signing out of that Google account in the browser invalidates the copied session; refresh the headers after signing back in or if the session expires.</p>
                  <p>This is separate from the optional YouTube Data API key above. A Data API key can replace the downloader's search fallback, but it does not authenticate YouTube Music discovery.</p>
                </SetupGuideModal>
              )}
        </div>

        {/* Slskd section */}
        <div className="flex flex-col gap-4">
          <ToggleRow
            checked={isEnabled("slskd")}
            onChange={v => toggleService("slskd", v)}
            name="Slskd"
            desc="Downloads from the Soulseek P2P network · requires a running Slskd instance"
          />
          <Collapse open={isEnabled("slskd")}>
            <div className="flex flex-col gap-4 pl-4 border-l border-ui-border ml-1 pb-1">
              <TextField label="Slskd URL">
                <input type="text" className={inputCls} value={slskdUrl} onChange={e => setField('slskdUrl', e.target.value)}
                  placeholder="e.g. http://192.168.1.100:5030" disabled={isLocked('SLSKD_URL')} />
              </TextField>
              <TextField label="Slskd API Key">
                <input type="password" className={inputCls} value={slskdApiKey} onChange={e => setField('slskdApiKey', e.target.value)}
                  autoComplete="off" spellCheck={false} disabled={isLocked('SLSKD_API_KEY')} />
              </TextField>
              <TextField label="File extensions"
                hint="Comma-separated list of extensions to prefer, in priority order. No spaces.">
                <input type="text" className={inputCls} value={extensions} onChange={e => setField('extensions', e.target.value)}
                  placeholder="flac,mp3" autoComplete="off" spellCheck={false} disabled={isLocked('EXTENSIONS')} />
              </TextField>
              {/* Show keyword exclusion when YouTube isn't enabled — otherwise it lives in the YouTube section */}
              <Collapse open={!isEnabled("youtube")}>
                <TextField label="Exclude keywords"
                  hint="Leave blank to use the defaults shown.">
                  <input type="text" className={inputCls} value={filterList} onChange={e => setField('filterList', e.target.value)}
                    placeholder="live,remix,instrumental,extended,clean,acapella" autoComplete="off" spellCheck={false} disabled={isLocked('FILTER_LIST')} />
                </TextField>
              </Collapse>
              <p className="text-[12px] text-muted leading-relaxed">Explo automatically moves completed downloads into its non-curated music folder.</p>
              {/* Only show download dir here when YouTube isn't also enabled — otherwise it lives in the YouTube section */}
              <Collapse open={!isEnabled("youtube")}>
                <div className="flex flex-col gap-4 pt-4 pb-1">
                  {!tenantMode && (<TextField label="Download directory"
                    hint="Custom download directory. Leave blank to use the default (recommended when running in a container).">
                    <DirInput value={downloadDir} onChange={v => setField('downloadDir', v)} disabled={isLocked('DOWNLOAD_DIR')}
                      placeholder="/data/" />
                  </TextField>)}
</div>
              </Collapse>
            </div>
          </Collapse>
        </div>

        {/* Lidarr section */}
        <div className="flex flex-col gap-4">
          <ToggleRow
            checked={isEnabled("lidarr")}
            onChange={v => toggleService("lidarr", v)}
            name="Lidarr"
            desc="Requests albums via Lidarr · requires a running Lidarr instance"
          />
          <Collapse open={isEnabled("lidarr")}>
            <div className="flex flex-col gap-4 pl-4 border-l border-ui-border ml-1 pb-1">
              <TextField label="Lidarr URL">
                <input type="text" className={inputCls} value={lidarrUrl} onChange={e => setField('lidarrUrl', e.target.value)}
                  placeholder="e.g. http://192.168.1.100:8686" disabled={isLocked('LIDARR_URL')} />
              </TextField>
              <TextField label="Lidarr API Key">
                <input type="password" className={inputCls} value={lidarrApiKey} onChange={e => setField('lidarrApiKey', e.target.value)}
                  autoComplete="off" spellCheck={false} disabled={isLocked('LIDARR_API_KEY')} />
              </TextField>
              <TextField label="Lidarr Root Folder"
                hint="Root Folder name from Lidarr. Leave blank to use Lidarr's default (or the first available folder).">
                <input type="text" className={inputCls} value={lidarrRootFolder} onChange={e => setField('lidarrRootFolder', e.target.value)}
                  placeholder="Music" autoComplete="off" spellCheck={false} disabled={isLocked('LIDARR_ROOT_FOLDER')} />
              </TextField>
              <p className="text-[12px] text-muted leading-relaxed">Explo automatically moves completed album downloads into its non-curated music folder.</p>
              {/* Only show download dir here when previous downloaders aren't enabled — otherwise it lives in the YouTube or slskd section */}
              <Collapse open={!isEnabled("youtube") && !isEnabled("slskd")}>
                <div className="flex flex-col gap-4 pt-4 pb-1">
                   <p className="text-[12px] text-muted leading-relaxed">
                      <strong>Alternative:</strong> Create a dedicated Root Folder for Explo in Lidarr and define it above. Lidarr will handle organizing downloads itself, allowing you to leave "Move completed downloads" disabled.
                  </p>
                  {!tenantMode && (<TextField label="Download directory"
                    hint="Custom download directory. Leave blank to use the default (recommended when running in a container).">
                    <DirInput value={downloadDir} onChange={v => setField('downloadDir', v)} disabled={isLocked('DOWNLOAD_DIR')}
                      placeholder="/data/" />
                  </TextField>)}
</div>
              </Collapse>
            </div>
          </Collapse>
        </div>
      </div>

      <div className="mt-8 flex">
        <BackBtn onClick={onBack} />
        <NextBtn onClick={onFinish} disabled={!valid()} saving={saving} label="Review →" />
      </div>
    </div>
  );
}

function ReviewStep({ fields, tokenConfigured, browserAuthReady, youtubeApiKeyConfigured, secretConfigured, onBack, onFinish, saving }) {
  const playlistLabels = {
    "weekly-exploration": "Weekly Exploration",
    "weekly-jams": "Weekly Jams",
    "daily-jams": "Daily Jams",
    "fresh-releases": "Fresh Releases",
  }
  const playlists = fields.discoveryMode === "playlist"
    ? Object.entries(fields.checked).filter(([, enabled]) => enabled).map(([key]) => playlistLabels[key] || key)
    : []
  const providers = fields.dlServices.map(service => ({
    youtube: "YouTube",
    slskd: "Soulseek / slskd",
    lidarr: "Lidarr",
  }[service] || service))
  let mediaCredentialsReady = true
  if (fields.system === "jellyfin") {
    mediaCredentialsReady = !!fields.systemUsername.trim() && (secretConfigured.API_KEY || !!fields.apiKey.trim())
  } else if (fields.system === "emby" || fields.system === "plex") {
    mediaCredentialsReady = fields.authMethod === "apikey"
      ? (secretConfigured.API_KEY || !!fields.apiKey.trim())
      : (!!fields.systemUsername.trim() && (secretConfigured.SYSTEM_PASSWORD || !!fields.systemPassword.trim()))
  } else if (fields.system === "subsonic") {
    mediaCredentialsReady = !!fields.systemUsername.trim() && (secretConfigured.SYSTEM_PASSWORD || !!fields.systemPassword.trim())
  }
  if (fields.adminCredentials) {
    const adminReady = fields.adminAuthMethod === "apikey"
      ? (secretConfigured.ADMIN_API_KEY || !!fields.adminApiKey.trim())
      : (!!fields.adminSystemUsername.trim() && (secretConfigured.ADMIN_SYSTEM_PASSWORD || !!fields.adminSystemPassword.trim()))
    mediaCredentialsReady = mediaCredentialsReady && adminReady
  }
  const Row = ({ title, children }) => (
    <div className="border-b border-ui-border py-3 last:border-0">
      <div className="text-[11px] uppercase tracking-wide text-muted mb-1">{title}</div>
      <div className="text-[13px] text-white">{children}</div>
    </div>
  )

  return (
    <div>
      <div className="text-[11px] text-accent uppercase tracking-[1.5px] mb-3">Step 4 of 4</div>
      <h1 className="text-[26px] font-bold text-white mb-2">Review and finish</h1>
      <p className="text-[13px] text-muted mb-5">Check the integrations you enabled. You can go back and change anything before finishing. Secrets are never shown here.</p>
      <div className="rounded-xl border border-ui-border bg-surface px-4">
        <Row title="Discovery">
          {fields.user.trim()
            ? <>{'ListenBrainz · '}{fields.user}<div className="text-[11px] text-muted mt-1">{fields.discoveryMode === "playlist" ? (playlists.length ? playlists.join(", ") : "No playlists scheduled") : "API recommendations"} · Token {tokenConfigured || fields.userToken.trim() ? "configured" : "missing"}</div></>
            : "Skipped — no discovery account configured"}
        </Row>
        <Row title="Media system">
          {fields.system ? <>{fields.system[0].toUpperCase()+fields.system.slice(1)}{fields.systemUrl ? <span className="text-muted"> · {fields.systemUrl}</span> : null}<div className="text-[11px] text-muted mt-1">Required connection details: {mediaCredentialsReady ? "present" : "incomplete"}</div></> : "Skipped — no media system configured"}
        </Row>
        <Row title="YouTube Music connection">
          {browserAuthReady ? "Browser headers connected" : "Not configured — optional unless you use YouTube Music discovery or the ytmusicapi search fallback"}
        </Row>
        <Row title="Download providers">
          {providers.length ? providers.join(", ") : "Skipped — no download provider enabled"}
          {fields.dlServices.includes("youtube") && (
            <div className="text-[11px] text-muted mt-1">
              YouTube Data API key: {youtubeApiKeyConfigured || fields.youtubeApiKey.trim() ? "configured" : "not configured"}
            </div>
          )}
          {fields.dlServices.includes("slskd") && <div className="text-[11px] text-muted mt-1">slskd URL and API key: {fields.slskdUrl.trim() && (secretConfigured.SLSKD_API_KEY || fields.slskdApiKey.trim()) ? "configured" : "incomplete"}</div>}
          {fields.dlServices.includes("lidarr") && <div className="text-[11px] text-muted mt-1">Lidarr URL and API key: {fields.lidarrUrl.trim() && (secretConfigured.LIDARR_API_KEY || fields.lidarrApiKey.trim()) ? "configured" : "incomplete"}</div>}
        </Row>
      </div>
      <p className="text-[12px] text-muted mt-4">Explo manages your music folders, download locations, private configuration and database automatically. You can update integrations later by rerunning the setup wizard from Settings.</p>
      <div className="mt-8 flex">
        <BackBtn onClick={onBack} />
        <NextBtn onClick={onFinish} saving={saving} label="Finish setup" />
      </div>
    </div>
  )
}

// ── Wizard ────────────────────────────────────────────────────────────────────
// Owns all wizard state and calls wizardStep1/2/3 APIs to save each step.
// Receives existing config/envSources from App to pre-populate fields.

export default function Wizard({
  config,
  envSources,
  bgUrl,
  bgLoaded,
  onBgLoad,
  onComplete,
}) {
  const [step, setStep] = useState(1);
  const [saving, setSaving] = useState(false);

  const [fields, setFields] = useState(() => {
    return {
      // Step 1
      user: config.LISTENBRAINZ_USER || "",
      userToken: "",
      discoveryMode: config.LISTENBRAINZ_DISCOVERY || "playlist",
      checked: {
        "weekly-exploration": !!config.WEEKLY_EXPLORATION_SCHEDULE,
        "weekly-jams": !!config.WEEKLY_JAMS_SCHEDULE,
        "daily-jams": !!config.DAILY_JAMS_SCHEDULE,
        "fresh-releases": !!config.FRESH_RELEASES_SCHEDULE,
      },
      // Step 2
      system: config.EXPLO_SYSTEM || (config.TENANT_MODE === "true" ? "subsonic" : ""),
      authMethod: config.SYSTEM_AUTH_METHOD || (config.API_KEY_CONFIGURED === "true" ? "apikey" : "password"),
      systemUrl: config.SYSTEM_URL || "",
      apiKey: config.API_KEY || "",
      libraryName: config.LIBRARY_NAME || "",
      systemUsername: config.SYSTEM_USERNAME || "",
      systemPassword: config.SYSTEM_PASSWORD || "",
      playlistDir: config.PLAYLIST_DIR || "",
      sleepMinutes: config.SLEEP || "",
      publicPlaylist: config.PUBLIC_PLAYLIST === "true",
      // Step 3
      downloadDir: config.DOWNLOAD_DIR || "",
      dlServices: (config.DOWNLOAD_SERVICES || "").split(",").filter(Boolean),
      youtubeApiKey: config.YOUTUBE_API_KEY || "",
      trackExtension: config.TRACK_EXTENSION || "",
      filterList: config.FILTER_LIST || "",
      slskdUrl: config.SLSKD_URL || "",
      slskdApiKey: config.SLSKD_API_KEY || "",
      lidarrUrl:        config.LIDARR_URL || '',
      lidarrApiKey:     config.LIDARR_API_KEY || '',
      lidarrRootFolder: config.LIDARR_ROOT_FOLDER || "",
      extensions: config.EXTENSIONS || "",
      adminCredentials: !!config.ADMIN_SYSTEM_USERNAME || config.ADMIN_SYSTEM_PASSWORD_CONFIGURED === "true" || config.ADMIN_API_KEY_CONFIGURED === "true",
      adminAuthMethod: config.ADMIN_SYSTEM_AUTH_METHOD || (config.ADMIN_API_KEY_CONFIGURED === "true" ? "apikey" : "password"),
      adminApiKey: "",
      adminSystemUsername: config.ADMIN_SYSTEM_USERNAME || "",
      adminSystemPassword: config.ADMIN_SYSTEM_PASSWORD || "",
    };
  });


  const setField = (key, val) => setFields((prev) => ({ ...prev, [key]: val }));
  const tenantMode = config.TENANT_MODE === "true";
  const tokenConfigured = config.LISTENBRAINZ_TOKEN_CONFIGURED === "true";
  const browserAuthConfigured = config.YTMUSIC_AUTH_CONFIGURED === "true";
  const [browserAuthReady, setBrowserAuthReady] = useState(browserAuthConfigured);
  const youtubeApiKeyConfigured = config.YOUTUBE_API_KEY_CONFIGURED === "true";
  const secretConfigured = {
    API_KEY: config.API_KEY_CONFIGURED === "true",
    SYSTEM_PASSWORD: config.SYSTEM_PASSWORD_CONFIGURED === "true",
    ADMIN_SYSTEM_PASSWORD: config.ADMIN_SYSTEM_PASSWORD_CONFIGURED === "true",
    ADMIN_API_KEY: config.ADMIN_API_KEY_CONFIGURED === "true",
    SLSKD_API_KEY: config.SLSKD_API_KEY_CONFIGURED === "true",
    LIDARR_API_KEY: config.LIDARR_API_KEY_CONFIGURED === "true",
  };

  const lockedKeys = Object.entries(envSources)
    .filter(
      ([k, s]) =>
        s === "env" && !k.endsWith("_SCHEDULE") && !k.endsWith("_FLAGS"),
    )
    .map(([k]) => k);

  async function handleStep1() {
    setSaving(true);
    try {
      const playlists = fields.user.trim() && fields.discoveryMode === "playlist"
        ? Object.entries(fields.checked).filter(([, v]) => v).map(([k]) => k)
        : [];
      await wizardStep1(fields.user.trim(), fields.userToken.trim(), fields.user.trim() ? playlists : [], fields.discoveryMode);
      if (fields.user.trim() && playlists.length > 0) {
        prefetchPlaylists(fields.user.trim(), playlists, {
          source: "wizard",
        }).catch(() => {});
      }
      setStep(2);
    } catch (e) {
      alert("Error saving: " + e.message);
    } finally {
      setSaving(false);
    }
  }

  async function handleStep2() {
    setSaving(true);
    try {
      await wizardStep2({
        system: fields.system,
        url: fields.systemUrl,

        auth_method: fields.system === "subsonic" ? "password" : fields.authMethod,

        api_key: fields.apiKey,
        username: fields.systemUsername,
        password: fields.systemPassword,

        admin_credentials: fields.adminCredentials,
        admin_auth_method: fields.system === "subsonic" ? "password" : fields.adminAuthMethod,
        admin_api_key: fields.adminApiKey,
        admin_system_username: fields.adminSystemUsername,
        admin_system_password: fields.adminSystemPassword,

        library_name: fields.libraryName,
        playlist_dir: fields.playlistDir,
        sleep: fields.sleepMinutes,
        public_playlist: fields.publicPlaylist,
      });
      setStep(3);
    } catch (e) {
      alert("Error saving: " + e.message);
    } finally {
      setSaving(false);
    }
  }

  async function handleStep3() {
    setSaving(true);
    try {
      await wizardStep3({
        download_dir: tenantMode ? "" : fields.downloadDir,
        download_services: rankDownloaders(fields.dlServices),
        youtube_api_key: fields.youtubeApiKey,
        track_extension: fields.trackExtension,
        filter_list: fields.filterList,
        slskd_url: fields.slskdUrl,
        slskd_api_key: fields.slskdApiKey,
        lidarr_url: fields.lidarrUrl,
        lidarr_api_key: fields.lidarrApiKey,
        lidarr_root_folder: fields.lidarrRootFolder,
        extensions: fields.extensions,
      });
      onComplete();
    } catch (e) {
      alert("Error saving: " + e.message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <div
      className="min-h-screen relative overflow-hidden flex items-center"
      style={{ background: "#121212" }}
    >
      {/* Artwork backdrop — blurred ambient glow, matches the Settings page treatment */}
      <div
        style={{
          position: "absolute",
          inset: 0,
          zIndex: 0,
          overflow: "hidden",
        }}
      >
        {bgUrl && (
          <img
            src={bgUrl}
            onLoad={onBgLoad}
            className={`transition-opacity duration-[1500ms] ${bgLoaded ? "opacity-100" : "opacity-0"}`}
            style={{
              position: "absolute",
              inset: 0,
              width: "100%",
              height: "100%",
              objectFit: "cover",
              filter: "blur(90px) saturate(1.8) brightness(0.14)",
              transform: "scale(1.15) translateZ(0)",
              willChange: "opacity",
            }}
            alt=""
          />
        )}
      </div>

      <div className="relative z-10 max-w-[520px] w-full mx-auto px-6 py-12">
        <div className="text-[20px] font-bold tracking-tight text-accent mb-10">
          Explo
        </div>

        {lockedKeys.length > 0 && (
          <div className="text-[12px] text-muted bg-surface border border-ui-border rounded-[6px] px-3.5 py-2.5 mb-6 leading-relaxed">
            You've set the following in your Docker environment, so they can't
            be changed here: <strong>{lockedKeys.join(", ")}</strong>
          </div>
        )}

        <div key={step} className="animate-fade-up">
          {step === 1 && (
            <Step1
              fields={fields}
              setField={setField}
              envSources={envSources}
              tokenConfigured={tokenConfigured}
              onNext={handleStep1}
              saving={saving}
            />
          )}
          {step === 2 && (
            <Step2
              fields={fields}
              setField={setField}
              envSources={envSources}
              secretConfigured={secretConfigured}
              tenantMode={tenantMode}
              onBack={() => setStep(1)}
              onNext={handleStep2}
              saving={saving}
            />
          )}
          {step === 3 && (
            <Step3
              fields={fields}
              setField={setField}
              envSources={envSources}
              tenantMode={tenantMode}
              browserAuthConfigured={browserAuthReady}
              onAuthConfigured={() => setBrowserAuthReady(true)}
              youtubeApiKeyConfigured={youtubeApiKeyConfigured}
              secretConfigured={secretConfigured}
              onBack={() => setStep(2)}
              onFinish={() => setStep(4)}
              saving={saving}
            />
          )}
          {step === 4 && (
            <ReviewStep
              fields={fields}
              tokenConfigured={tokenConfigured}
              browserAuthReady={browserAuthReady}
              youtubeApiKeyConfigured={youtubeApiKeyConfigured}
              secretConfigured={secretConfigured}
              onBack={() => setStep(3)}
              onFinish={handleStep3}
              saving={saving}
            />
          )}
        </div>
      </div>
    </div>
  );
}
