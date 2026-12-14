# Multi-user deployment test

The multi-user deployment uses one ZimaOS Compose template for both ordinary installations and clean first-run tests:

`docker-compose.multi-user.yaml`

There is no separate fresh-install Compose file. Each installation gets its own persistent AppData and music directory through the ZimaOS `$AppID` substitution.

## Prepare an isolated installation

1. Import `docker-compose.multi-user.yaml` into ZimaOS.
2. Assign this installation a unique AppID that is not used by another Explo installation. For a clean first-run test, use a new AppID rather than reusing an existing installation's data directory.
3. Confirm the generated paths resolve under:
   - `/DATA/AppData/<AppID>` for secrets, MariaDB, configuration and application data.
   - `/DATA/Media/Music/<AppID>` for the music mount.
4. If the music library is stored elsewhere on the host, change only the host side of the `/music` bind mount. Keep the container path `/music`.
5. The template exposes the web interface on host port `7291`. Change the host port if it conflicts with another service.

The template generates persistent database credentials and a tenant master key on first start. It preserves those files on restarts and image updates. Do not remove the secrets directory while the MariaDB data directory still exists: the database credentials and encryption key must remain paired with that database.

The template currently uses the feature branch's `multi-user-test` image tag. This is intentional while the multi-user work is being tested; do not substitute the upstream `latest` image, which does not contain these changes.

## First-run checks

1. Confirm the UI offers first-administrator creation; no account should exist in this isolated installation.
2. Create the first administrator. The administrator should go directly to the management dashboard; no music folder, tenant database, ListenBrainz token or personal wizard is requested.
3. Verify that the administrator has no tenant allocation, private music directory, tenant database, scoped tenant credentials or personal scheduled jobs.
4. Create an ordinary user through administrator account management and provision that user.
5. Sign in as the first ordinary user, select a dedicated subdirectory under `/music`, and complete personal setup.
6. Create a second ordinary user, provision it, then sign in as that user and select a different dedicated subdirectory under `/music`.
7. Verify that ordinary users cannot browse the administrator's or each other's music/data roots, or access administrator-only account management.
8. Verify that neither ordinary user can access the other's files, database, settings, credentials or job state.
9. Restart the installation and verify that accounts, tenant allocations and sessions persist and that each tenant's scheduled jobs are restored.
10. Deactivate one ordinary user and verify that their sessions and new job starts are rejected while the other tenant remains available.

Record any failed step and relevant redacted application logs before changing or resetting the installation.

## Inspect the installation

Use the ZimaOS container view or SSH to inspect the containers and logs. Docker commands on the server require `sudo`. Container names are assigned by the Compose project, so use `sudo docker ps` to identify the names rather than assuming a fixed name.

## Resetting a test installation

A true first-run test requires a new, unused AppID so MariaDB starts with an empty data directory. Do not delete the secrets or MariaDB directory of an existing installation as a shortcut: doing so can destroy the ability to decrypt tenant database credentials or make the database inaccessible.

Keep existing Explo installations and their AppData directories untouched. Only remove an isolated test installation after confirming that its data is disposable and that the AppID and host paths belong exclusively to that test.
