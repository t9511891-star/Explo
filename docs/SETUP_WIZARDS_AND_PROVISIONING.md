# First-run and advanced setup design

Status: multi-user implementation design.

## Account roles and first run

The first account is the administrator and is a control-plane identity only. It manages the server and other accounts; it is not an ordinary music user.

### Administrator bootstrap

1. The deployment operator configures the control database, tenant provisioner, master key, Explo storage root and approved music roots through protected server environment settings.
2. On first launch, the UI asks only for the first administrator username and password.
3. The administrator is authenticated and taken directly to the server-management dashboard.
4. The dashboard displays server-approved music roots and account lifecycle controls.

The administrator does not receive a tenant allocation, catalogue database, music directory, personal configuration, service tokens, discovery settings, downloads, playlist jobs or personal advanced setup. The administrator cannot enter the ordinary user's setup wizard or use tenant-scoped music APIs.

Approved music roots are deployment-level settings, not values chosen by an administrator's personal music setup. Changing them requires changing the protected server configuration.

### Managed-user provisioning and personal setup

The administrator creates an ordinary user account and provisions that account's private data directories, database, restricted credentials and initial verified backup. This stage does not ask the administrator to choose the other user's music folder.

The new account enters the `awaiting_music_root` state. On first login (after changing any temporary password), the user sees a separate personal folder-selection screen. It lists server-approved music roots, and the user selects their own existing library directory as a dedicated subdirectory within one of them, never the shared root itself. The server validates writability and rejects any directory that overlaps another tenant's music or data allocation. Only then does the tenant become `ready` and the advanced integration wizard become available.

A user can assign their music root only once through this setup flow. Changing it later requires a separate migration workflow; it is not an ordinary settings field.

Provisioning is recoverable and fail-closed. A user tenant is unavailable until every required step has completed and verification succeeds. Retrying provisioning must not overwrite an existing library or database.

### Advanced setup wizard

Advanced setup configures optional integrations for ordinary users after their tenant is ready:

- Media server: Navidrome and supported Emby, Jellyfin, Plex, Subsonic or MPD integrations.
- ListenBrainz: username, user token, discovery mode and scheduled playlists.
- YouTube Data API key.
- YouTube Music authentication mode and per-tenant auth file.
- Download providers and their credentials (YouTube/yt-dlp, Soulseek/slskd, Lidarr).
- Notification providers and other feature-specific options.

Secrets are write-only from the UI. Integration tests execute server-side and must not expose credentials in logs or responses.

## MariaDB provisioning model

MariaDB must already be reachable by the Explo server, and the deployment must supply a server-side provisioning credential. This is a deployment setting, not a per-user wizard field.

The provisioner credential is stored in a protected server environment, used only by the provisioning service, never exposed to tenant handlers, and restricted to tenant database/account lifecycle operations.

For each ordinary user tenant, generate database and account identifiers from the immutable internal user ID. Generate separate random passwords for the tenant catalogue write account and custom-query account, scoped only to that tenant database.

The control-plane database contains account/authentication records, persistent session hashes, tenant allocations and provisioning state. It never stores catalogue records. The administrator has a row in `users` but deliberately has no row in `tenant_allocations`. Tenant DB credentials are encrypted using the application master key; plaintext credentials are never stored.

## Folder layout

The storage base is deployment-configured and writable by the Explo service. The browser may select only from server-approved music roots.

A server-generated tenant directory is allocated per ordinary user's immutable ID, for example:

- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/config/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/cache/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/cache/covers/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/cache/playlists/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/logs/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/backups/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/tmp/`
- `<EXPLO_STORAGE_ROOT>/users/<opaque-user-id>/quarantine/`

The administrator receives none of these directories. Each ordinary user's music root is a separately selected path. Filesystem operations must resolve beneath the authenticated user's registered roots.

## Setup and lifecycle states

Ordinary tenant states include `uninitialized`, `awaiting_music_root`, `folders_ready`, `database_provisioning`, `database_ready`, `backup_verified`, `ready`, `failed_recoverable` and `disabled`. Administrators use the distinct control-plane state `admin`; this is not a tenant provisioning state.

The administrator can create, provision, deactivate and reactivate ordinary accounts. Deactivation blocks new sessions and jobs without deleting data. Administrator accounts cannot be disabled through ordinary user lifecycle controls.

## Security and tests

- The first account is created only while the control plane has no users.
- Every authenticated ordinary user request resolves tenant allocation from the session's immutable user ID. Administrator requests never invoke tenant resolution.
- Admin-only account management uses identity authentication, not tenant authentication.
- Admins cannot access personal config, playlist, download, logs, file-browser, discovery or job endpoints.
- Only enabled ordinary users with ready tenant allocations receive scheduled jobs.
- Password hashing, CSRF protection, session invalidation, login rate limiting and server-side path validation remain enforced.
- Verify that ordinary users cannot access each other's files, DB, config, playlists, caches, logs, backups, jobs or event streams.
- Verify that an administrator has no tenant allocation, tenant database, personal storage directory or scheduled tenant job.
- Missing provisioning credentials must fail closed; never create shared/default DB accounts.
