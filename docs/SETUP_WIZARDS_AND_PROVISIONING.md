# First-run and advanced setup design

Status: implementation design for the multi-user isolation milestone.

## User experience

Explo has two distinct setup wizards. They are available during first run and can be reopened from Settings without destroying existing data.

### Initial setup wizard

The initial wizard is deliberately short and establishes only the resources required for a safe tenant. The storage base and allowed music roots are deployment settings; they are not arbitrary browser inputs.

1. Create the first administrator account (username and password; password is hashed server-side).
2. Choose the administrator's own music-library root from the server-approved locations.
3. Show the private directory layout Explo will prepare and validate that the service account can create, read, write and remove a temporary test file in the selected music root.
4. Create the administrator's private data layout (configuration, cache, artwork, logs, playlists, jobs, backups and temporary/quarantine areas).
5. Provision the administrator's catalogue database and restricted database accounts through the server-side provisioner.
6. Verify both write and read-only database connections.
7. Create and restore-verify the first tenant backup, then mark the administrator's tenant ready.
8. Show a completion summary and direct the administrator to their personal advanced setup wizard.

### Managed-user provisioning and personal folder selection

The administrator creates an account and provisions its private data directories, database, restricted credentials and initial verified backup. This stage does not ask the administrator to choose the other user's music folder.

The new account enters the "awaiting_music_root" state. On first login (after changing any temporary password), the user sees a separate personal folder-selection screen. It lists the server-approved music roots, and the user selects their own existing library directory as a dedicated subdirectory within one of them, never the shared root itself. The server validates writability and rejects any directory that overlaps another tenant's music or data allocation. Only then does the tenant become "ready" and the advanced integration wizard become available.

A user can assign their music root only once through this setup flow. Changing it later requires a separate, deliberate migration workflow; it is not an ordinary settings field.

Provisioning is a recoverable state machine. A user/tenant is unavailable until every required step has completed and verification succeeds. Re-running the wizard resumes or repairs an incomplete setup; it must not overwrite an existing library or database.

The wizard never asks the user to log into MariaDB, create databases manually, or paste database passwords.

### Advanced setup wizard

Advanced setup configures optional integrations after the tenant is ready. Sections are independently saveable, testable and reopenable:

- Media server: Navidrome (and existing supported Emby, Jellyfin, Plex, Subsonic or MPD integrations), URL, credentials and library details.
- ListenBrainz: username, user token, discovery mode and scheduled playlists.
- YouTube Data API key.
- YouTube Music authentication mode and per-tenant auth file.
- Download providers and their credentials (YouTube/yt-dlp, Soulseek/slskd, Lidarr).
- Notification providers and other feature-specific options as their features are enabled.

Secrets are write-only from the UI: the server may report whether a secret is configured, but never returns its value. Integration test actions execute server-side and must not expose credentials in logs or responses.

## MariaDB provisioning model

A browser wizard cannot safely create databases on its own. MariaDB must already be reachable by the Explo server, and the deployment must supply a server-side provisioning credential. This is a one-time operator/deployment setting, not a per-user wizard field.

The provisioner credential:
- is stored in a deployment secret or protected server environment, never in the browser or control-plane database;
- is used only by the provisioning service;
- is never used for ordinary catalogue queries;
- is never exposed to tenant request handlers;
- is required to create/drop tenant databases and accounts and assign narrowly scoped grants.

If the deployment does not provide a provisioner credential, the initial wizard must stop at a clear prerequisite screen. It must not silently fall back to MariaDB root, reuse a shared application account, or create an insecure shared catalogue.

For each tenant, generate server-side database and account identifiers from the immutable internal user ID. Generate separate random passwords for:
- tenant catalogue write account, granted only the privileges required on that tenant database;
- tenant custom-query account, granted SELECT only on that tenant database.

The control-plane database has its own restricted application account. It stores account/authentication records, persistent session hashes, tenant allocation and provisioning state only. It never stores catalogue records. If tenant DB credentials must be persisted for reconnecting after restart, encrypt them using an application master key supplied outside the database; never store plaintext credentials.

## Folder layout

The storage base is deployment-configured and must be writable by the Explo service. The browser may select only from server-approved roots; arbitrary absolute paths from request bodies are never accepted.

A server-generated tenant directory is allocated per immutable user ID, for example:

- `<EXplo_ROOT>/users/<opaque-user-id>/config/`
- `<EXplo_ROOT>/users/<opaque-user-id>/cache/`
- `<EXplo_ROOT>/users/<opaque-user-id>/cache/covers/`
- `<EXplo_ROOT>/users/<opaque-user-id>/cache/playlists/`
- `<EXplo_ROOT>/users/<opaque-user-id>/logs/`
- `<EXplo_ROOT>/users/<opaque-user-id>/backups/`
- `<EXplo_ROOT>/users/<opaque-user-id>/tmp/`
- `<EXplo_ROOT>/users/<opaque-user-id>/quarantine/`

The music root is a separately selected/approved path. The wizard validates it but does not move, rename, rewrite or delete existing music. It must not create the music root inside another tenant's allocated directory.

Use restrictive directory permissions and atomic creation. Reject symlinked roots and path escapes. Every filesystem operation after setup must resolve beneath the authenticated tenant's registered roots.

## Control-plane data model

The control database contains:
- `users`: immutable ID, normalized unique username, password hash, role, enabled state, timestamps;
- `sessions`: hash of opaque session token, user ID, expiry, creation and last-seen timestamps;
- `tenant_allocations`: user ID, generated database name, approved music/data roots, provisioning state, encrypted tenant DB credentials, schema version and timestamps;
- `control_schema_migrations`: control-plane migration versions.

No track, artist, release, playlist, metadata, discovery or listening-history data belongs in these tables.

Persistent sessions must contain the immutable user ID. Rotate the session identifier after login, invalidate it on logout/account disablement, and store only a cryptographic hash of the bearer token. Session cookies are HttpOnly, SameSite=Lax, Secure under HTTPS; mutating routes retain CSRF protection.

## Backup policy

Backups are tenant-scoped and use the tenant's least-privilege backup/export mechanism or a dedicated backup credential scoped to that tenant. The wizard verifies the configured backup directory is inside the tenant's allocated data root, writable, and has sufficient free space.

Initial setup performs an actual export and restores it into a temporary isolated database before marking the tenant ready. A failed export or restore leaves the tenant recoverable and never replaces the last known-good backup.

Keep a last-known-good backup. Replace the rolling backup only after a new export completes and passes integrity checks. Create dated snapshots separately; prune old snapshots only after a new snapshot is verified. A failed backup must never remove or overwrite the last known-good copy.

The control-plane database is not part of an individual tenant backup. The deployment operator must include it in the MariaDB server backup policy and retain the exact `EXPLO_TENANT_MASTER_KEY` securely alongside the recovery procedure. Restoring the control database without the matching master key makes the encrypted tenant database credentials unusable. Tenant backups alone are not a complete server recovery.

## Setup and lifecycle states

Suggested states:
- `uninitialized`
- `awaiting_music_root`
- `admin_created`
- `folders_ready`
- `database_provisioning`
- `database_ready`
- `backup_verified`
- `ready`
- `failed_recoverable`
- `disabled`

All transitions are server-side, idempotent where possible, auditable and bound to the tenant ID. A failed or partial tenant cannot access catalogue APIs or start jobs.

## Security and tests

- Tenant .env files cannot override server-only database, storage, authentication, web-server or executable-path settings. The raw editor and reset flow omit those keys.
- Tenant run processes receive a minimal environment rather than inheriting other users' credentials or control-plane secrets from the web-server process.
- The first account is created only while the control plane has no users; subsequent account creation requires explicit authenticated administrator authority.
- Username normalization and uniqueness are enforced in the database.
- Password policy and rate limiting protect login and setup endpoints.
- Never trust user ID, database name, DB username, storage root or backup path supplied by the browser.
- Every authenticated request resolves tenant allocation from the session's immutable user ID.
- Verify that two users cannot read or mutate each other's files, DB, config, playlists, caches, logs, backups, jobs or event streams.
- Verify that missing provisioning credentials fail closed and do not create shared/default DB accounts.
- Test restart persistence, session invalidation, setup retry, backup failure preservation and restore isolation.
