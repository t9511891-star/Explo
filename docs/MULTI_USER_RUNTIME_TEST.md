# Clean multi-user runtime test

This stack is deliberately separate from any existing Explo, MariaDB or music-server installation. It builds the current checkout and starts a dedicated MariaDB container with its own named volume. MariaDB is not published on a host port.

## Prepare a fresh test environment

Run these commands from the repository root on the test host:

```sh
cp .env.multi-user-test.example .env.multi-user-test
sed -i "s#^MARIADB_ROOT_PASSWORD=.*#MARIADB_ROOT_PASSWORD=$(openssl rand -hex 32)#" .env.multi-user-test
sed -i "s#^CONTROL_DB_PASSWORD=.*#CONTROL_DB_PASSWORD=$(openssl rand -hex 32)#" .env.multi-user-test
sed -i "s#^PROVISIONER_DB_PASSWORD=.*#PROVISIONER_DB_PASSWORD=$(openssl rand -hex 32)#" .env.multi-user-test
```

The three password commands generate distinct hexadecimal passwords. Generate the master key separately:

```sh
sed -i "s#replace_with_openssl_rand_base64_32#$(openssl rand -base64 32 | tr -d '\n')#" .env.multi-user-test
```

Keep `.env.multi-user-test` private. Do not commit it or share its contents. The master key must remain unchanged while the control database exists; losing it makes encrypted tenant database credentials unrecoverable.

Create empty bind-mount directories and start the stack:

```sh
mkdir -p .test-runtime/config .test-runtime/data \
  .test-runtime/music/admin-library \
  .test-runtime/music/user-a-library \
  .test-runtime/music/user-b-library
docker compose --env-file .env.multi-user-test -f docker-compose.multi-user-test.yaml up -d --build
```

The web UI is available at `http://<test-host>:7291`. The approved test music root visible inside the container is `/music`. Only ordinary users choose dedicated subdirectories such as `/music/user-a-library` and `/music/user-b-library`; the admin does not choose a music folder. Account passwords must contain at least 6 characters. The application data root is `/opt/explo/data`. No existing music directory is mounted.

## First-run checks

1. Confirm the UI offers first-administrator creation; no account should exist.
2. Create the first administrator. The administrator should go directly to the management dashboard; no music folder, tenant database, ListenBrainz token or personal wizard is requested.
3. Verify that the administrator has no tenant allocation, private music directory, tenant database, scoped tenant credentials or personal scheduled jobs.
4. Create an ordinary user through administrator account management and provision that user.
5. Sign in as the first ordinary user, select `/music/user-a-library`, and complete personal setup.
6. Create a second ordinary user, provision it, then sign in as that user and select `/music/user-b-library`.
7. Verify that ordinary users cannot browse the administrator's or each other's music/data roots, or access administrator-only account management.
8. Verify that neither ordinary user can access the other's files, database, settings, credentials or job state.
9. Restart the stack and verify that accounts, tenant allocations and sessions persist and that each tenant's scheduled jobs are restored.
10. Deactivate one ordinary user and verify that their sessions and new job starts are rejected while the other tenant remains available.

Record any failed step and relevant redacted application logs before resetting the environment.

## Inspect the test stack

```sh
docker compose --env-file .env.multi-user-test -f docker-compose.multi-user-test.yaml ps
docker compose --env-file .env.multi-user-test -f docker-compose.multi-user-test.yaml logs --tail=200 explo
docker compose --env-file .env.multi-user-test -f docker-compose.multi-user-test.yaml logs --tail=100 mariadb
```

## Completely reset the test environment

This destroys only the dedicated multi-user test stack and its database volume. It does not target any existing MariaDB or Explo container:

```sh
docker compose --env-file .env.multi-user-test -f docker-compose.multi-user-test.yaml down -v --remove-orphans
rm -rf .test-runtime
```

Keep the test env file if you intentionally want to reuse its credentials and master key. For a genuinely fresh first-run test, remove it too and generate new values:

```sh
rm -f .env.multi-user-test
```

The MariaDB initialization script runs only when its data volume is empty. A normal container restart does not recreate accounts or reset the database.
