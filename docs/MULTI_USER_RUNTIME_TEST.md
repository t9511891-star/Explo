# Multi-user deployment test

The integrated multi-user test deployment uses:

- Compose template: `docker-compose.multi-user.yaml`
- Image: `ghcr.io/t9511891-star/explo:integrated-phase3-music-management`
- MariaDB: `mariadb:11.4.14` (intentionally pinned)
- Suggested ZimaOS application display name: `Explo-Test`
- Compose project name: `explo-test`; requested container names: `explo-test`, `explo-test-db`, and `explo-test-init` (verify whether the installed ZimaOS version honours these overrides)
- Web interface: host port `7292`, container port `7288`
- Container timezone default: `Europe/Amsterdam` (override `TZ` if the server should use another timezone)

This is a fresh test installation, not an update to either existing production Explo instance.

## Prepare the isolated server paths

The template uses these persistent paths. ZimaOS may assign a generated internal AppID for AppData; the music-library directory is deliberately fixed to the readable name `explo-test`:

| Purpose | Host path |
|---|---|
| MariaDB data | `/DATA/AppData/<AppID>/mariadb` |
| Explo configuration | `/DATA/AppData/<AppID>/config` |
| Explo private tenant data and database backups | `/DATA/AppData/<AppID>/data` |
| Generated credentials and encryption key | `/DATA/AppData/<AppID>/secrets` |
| MariaDB initialization script | `/DATA/AppData/<AppID>/bootstrap` |
| Approved music root | `/media/Internal HDD-Storage/Navidrome/explo-test` |

Before importing the template, connect to the ZimaOS server over SSH and create the isolated music directory:

```sh
sudo mkdir -p "/media/Internal HDD-Storage/Navidrome/explo-test"
sudo ls -ld "/media/Internal HDD-Storage/Navidrome/explo-test"
```

Check that the directory is writable by the container's runtime user. The current image defaults to running as root unless PUID/PGID are explicitly set. Do not change ownership recursively on the parent Navidrome music directory.

The MariaDB backup created during each user's provisioning is stored beneath that user's private data directory, under `data/users/<user-id>/backups/`. It is not stored in a separate `database` folder under the music library.

## Import and start

1. Import `docker-compose.multi-user.yaml` into ZimaOS as a **new application**.
2. Name the application `Explo-Test` where ZimaOS exposes an application name field. The Compose file requests project name `explo-test` and explicit container names, but ZimaOS may override them and may still assign a generated internal AppID for `/DATA/AppData`; this must not change the fixed music-library directory name `explo-test`.
3. Confirm that private application paths resolve under `/DATA/AppData/<AppID>` and that the music bind mount is exactly `/media/Internal HDD-Storage/Navidrome/explo-test:/music`, regardless of the internal AppID ZimaOS assigns.
4. Confirm host port `7292` is unused. If it is occupied, change both the Explo port mapping and the `x-casaos.port_map` value to the same free host port. Keep the container port `7288`.
5. Start the application and wait for MariaDB's health check and the Explo container's health check to pass.
6. Open `http://<server-address>:7292`.

The `secrets-init` service generates MariaDB passwords and the tenant master key on first start. It stores them in the AppID-specific secrets directory and preserves them on restarts and image updates. The MariaDB initialization script creates the control database and restricted provisioner account when MariaDB initializes its empty data directory.

**Never delete or replace the secrets directory while its MariaDB data directory is retained.** The credentials and encryption key must remain paired with that database. A new clean first-run test requires a new unused AppID and therefore new isolated directories.

## First-run and multi-user checks

1. Confirm the UI offers first-administrator creation and that no account exists in this new installation.
2. Create the first administrator. The administrator should go directly to the management dashboard; no personal music folder, tenant database, ListenBrainz token or user setup wizard should be requested.
3. Confirm the administrator has no tenant allocation, private music directory, tenant database, scoped tenant credentials or personal scheduled jobs.
4. Create an ordinary user through administrator account management and provision that user.
5. Confirm provisioning automatically creates that user's private music folder beneath `/music`, including `curated` and `non-curated`. There is no manual music-root selection step.
6. Sign in as the ordinary user and complete the personal setup wizard.
7. Create and provision a second ordinary user. Confirm a different private music folder and tenant database are created automatically.
8. Verify ordinary users cannot browse the administrator's or each other's music/data roots, or access administrator-only account management.
9. Verify neither ordinary user can access the other's files, database, settings, credentials, cache, logs, backups or job state.
10. Restart Explo and MariaDB. Verify accounts, tenant allocations, configuration and data persist and tenant scheduled jobs are restored.
11. Deactivate one ordinary user and verify their sessions and new job starts are rejected while the other tenant remains available.
12. Re-enable the account and verify its existing data remains available.
13. Exercise a recoverable provisioning failure and safe retry without deleting existing data.

Record failed steps and relevant redacted logs before changing or resetting the installation. Do not include passwords, tokens, cookies, browser headers or encryption keys in logs or screenshots.

## Inspect the installation

Use the ZimaOS container view or SSH. Docker commands on the server require `sudo`. The template requests readable container names (`explo-test`, `explo-test-db`, `explo-test-init`). ZimaOS may override these; inspect the actual names rather than assuming the request was honoured:

```sh
sudo docker ps
sudo docker logs <explo-container-name>
sudo docker logs <mariadb-container-name>
```

## Resetting a test installation

A true first-run test requires a new, unused AppID so MariaDB starts with an empty data directory. Do not delete the secrets or MariaDB directory of an existing installation as a shortcut: doing so can destroy the ability to decrypt tenant database credentials or make the database inaccessible.

Keep the production AppIDs, containers, secrets, MariaDB data and music directories untouched. Only remove an isolated test installation after confirming that its AppID and every host path belong exclusively to that disposable test.
