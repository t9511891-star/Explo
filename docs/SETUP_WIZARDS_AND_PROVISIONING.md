# First-run and personal setup design

Status: implemented on `feature/multi-user-isolation`. Go tests and Docker build pass in CI; isolated ZimaOS runtime validation remains pending.

## Product principle

Ask each person only for information Explo cannot determine or retrieve safely itself. Everything else should be provisioned or inferred automatically, with sensible defaults and optional advanced choices. The wizard should explain why a value is needed, validate it, and keep the user in context.

## Administrator bootstrap

1. The deployment operator configures the control database, tenant provisioner, master key, Explo storage root and one primary approved music root through protected server environment settings.
2. On first launch, the UI asks only for the first administrator username and password.
3. The administrator is taken directly to the server-management dashboard.
4. The administrator creates ordinary accounts and provisions their environments.

The administrator is a control-plane identity only. It receives no tenant allocation, catalogue database, personal music directory, user configuration, integration credentials, discovery settings, downloads or scheduled tenant jobs.

The server's music root is deployment configuration. An administrator does not choose a music root per account during provisioning.

## Managed-user provisioning

Creating and provisioning an ordinary user must be a single, predictable admin workflow. Explo should automatically:

- Create the tenant's isolated MariaDB database and restricted credentials.
- Create the tenant's private data root under `<EXPLO_STORAGE_ROOT>/users/<immutable-user-id>/`.
- Create private `config`, `cache/covers`, `cache/playlists`, `logs`, `backups`, `tmp`, `tmp/slskd`, `tmp/lidarr` and `quarantine` directories.
- Create the user's music directory beneath the configured primary music root, using the account username as its folder name and replacing spaces with hyphens.
- Create the user's `curated` and `non-curated` music subdirectories.
- Set safe permissions and verify that the directories are real, writable, and remain within their approved roots.
- Create and verify an initial database backup.
- Mark the tenant ready only after every required step succeeds.

Example music layout:

```text
<music-root>/
  tim/
    curated/
    non-curated/
  ollie/
    curated/
    non-curated/
  jane-doe/
    curated/
    non-curated/
```

The database is a MariaDB schema, not a filesystem folder. The user must not be asked to create a database directory or provide database credentials.

Folder names are derived from normalized usernames, not request-supplied paths. Detect collisions case-insensitively (including names such as `Jane Doe` and `jane-doe`) and reject provisioning with a clear administrator-facing message. Never silently share or reuse another user's directory. Keep immutable user IDs for database and private-data directory names.

Provisioning and retries must be idempotent and non-destructive. Do not delete, move, overwrite or reorganize existing music. Do not change the music root of an already provisioned tenant as part of ordinary setup; a future move requires a separate migration workflow.

## First login and user wizard

After an ordinary user changes a temporary password, they should enter the personal setup wizard directly once their tenant is ready. There must be no music-folder selection page, filesystem path field, database setup step, or request for server-managed values.

The wizard should have a small number of understandable stages:

1. **Discovery** — ListenBrainz username and user token, discovery mode, and playlist schedules. Offer sensible defaults; allow users to disable optional scheduled playlists.
2. **Media system** — ask whether they use a supported media server. Only show the fields required for the selected system. Make this integration skippable if the user does not use a supported media server.
3. **Download providers** — show YouTube, Soulseek/slskd and Lidarr as optional providers. Ask only for fields required by enabled providers. Use automatic tenant music paths and sensible file-format/filter defaults; do not expose internal container paths.
4. **Review and finish** — summarize enabled integrations and whether required credentials are present. Allow the user to go back and edit before saving.

Avoid requiring every integration. Users should be able to finish with only the services they actually use, and configure additional services later in Settings. Clearly distinguish required fields for an enabled service from optional enhancements.

## In-app setup guides

Guides are optional, but the relevant guide button must be clearly visible next to the corresponding credential field. Use the same visible label, **Setup guide**, for consistency. Open an in-app dialog or side panel without losing wizard progress.

### ListenBrainz user token

The guide should explain:

1. Sign in to ListenBrainz (or create a free account).
2. Open the account settings page at https://listenbrainz.org/settings/.
3. Find the user token and copy it.
4. Return to Explo and paste it into the ListenBrainz token field.

The ListenBrainz username and token are distinct values. The UI must label them clearly. Never ask users to paste the token into chat, a public issue, or server logs.

### YouTube Music browser headers

The guide should explain that these headers are a personal browser session credential, not a YouTube Data API key.

1. Open https://music.youtube.com and sign in to the Google account whose YouTube Music session Explo should use.
2. Open browser Developer Tools and select the Network tab.
3. Trigger a YouTube Music page action that produces a request to `music.youtube.com`, such as opening Library or scrolling the page.
4. Filter network requests for `/browse` and select a successful POST request to the `music.youtube.com` domain.
5. In Firefox, right-click that request and choose **Copy > Copy Request Headers**.
6. In Chrome or Edge, open the request and copy its Request Headers section (or use Copy as cURL/fetch only if the UI provides clear extraction instructions).
7. Return to Explo and paste the copied request headers into the dedicated field.

The guide must mention that headers contain sensitive cookies and authorization data. Users must only paste them into their authenticated Explo instance, never share them publicly, and can revoke them by signing out of the Google account/session. Explain that credentials may need to be refreshed if the browser session expires.

The wizard must submit the pasted headers only over the authenticated, CSRF-protected endpoint. The server must call the installed ytmusicapi setup API with `headers_raw`, validate that the result is usable, and save the generated auth file under that tenant's private `config` directory with restrictive permissions. The raw headers and generated credentials must never be logged, echoed to the browser, or stored in shared process configuration. Do not include them in ordinary config responses or raw .env output.

The downloader's Python search helper must use the current tenant's generated auth file when one exists. Unauthenticated search may remain available as a fallback where supported. The YouTube Data API key remains a separate optional credential and must not be confused with browser headers.

## Credential handling

- Credentials are tenant-specific and stored only in the tenant's private configuration area (or another tenant-private secret store).
- Secret fields should be password-style inputs by default, with an explicit reveal control only where useful.
- After saving, return only a status such as configured/not configured. Never return the saved secret.
- Never include tokens, cookies, browser headers, API keys or passwords in logs, error responses, telemetry, config summaries or screenshots.
- Validate integrations server-side without exposing secret values. Use safe, actionable error messages.
- Tenant configuration and authentication files must be mode `0600`; private directories must be mode `0700`.

## Setup state and failure behavior

Tenant states include `uninitialized`, `folders_ready`, `database_provisioning`, `database_ready`, `backup_verified`, `ready`, `failed_recoverable` and `disabled`. Remove `awaiting_music_root` from the new setup flow.

An incomplete tenant cannot access personal application routes. If provisioning fails, show the administrator which stage failed and allow a safe retry. Preserve successfully created data and never require a destructive reset to retry. Existing installations with the legacy `awaiting_music_root` state need a non-destructive migration path that creates the derived username folder and required subdirectories before marking the tenant ready.

## MariaDB provisioning model

MariaDB must already be reachable by the Explo server, and the deployment must supply a server-side provisioning credential. This is a deployment setting, not a per-user wizard field.

The provisioner credential is stored in protected server configuration and used only by the provisioning service. For each ordinary user tenant, generate database and account identifiers from the immutable internal user ID. Generate separate random passwords for the tenant catalogue write account and custom-query account, scoped only to that tenant database.

The control-plane database contains account/authentication records, persistent session hashes, tenant allocations and provisioning state. It never stores catalogue records. The administrator has a row in `users` but deliberately has no row in `tenant_allocations`. Tenant DB credentials are encrypted using the application master key; plaintext credentials are never stored.

## Security and acceptance checks

- The first account is created only while the control plane has no users.
- Every authenticated ordinary user request resolves tenant allocation from the session's immutable user ID.
- Administrators never receive tenant context or personal tenant storage.
- Admin-only account management uses identity authentication, not tenant authentication.
- Ordinary users cannot access each other's files, DB, config, playlists, caches, logs, backups, jobs or event streams.
- User-supplied paths cannot escape approved roots; symlinks and path traversal are rejected.
- Username folder collisions are detected before provisioning and never cause shared storage.
- Provisioning retries do not delete, move or overwrite existing music or tenant data.
- ListenBrainz and YouTube Music setup guides are available at the point where their credentials are requested.
- YouTube Music browser headers are parsed and stored server-side in the current tenant's private config; no secret is returned or logged.
- A user can skip optional media-system and download integrations and still complete setup.
- Missing provisioning credentials fail closed; never create shared/default DB accounts.
