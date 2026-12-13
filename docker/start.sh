#!/bin/sh

# Load the persistent credentials created by the ZimaOS Compose bootstrap service.
# The file contains only shell-safe generated values (hex passwords and base64 key).
if [ -n "${EXPLO_SECRET_FILE:-}" ]; then
    if [ ! -r "$EXPLO_SECRET_FILE" ]; then
        echo "[setup] ERROR: multi-user secret file is missing or unreadable: $EXPLO_SECRET_FILE" >&2
        exit 1
    fi

    set -a
    . "$EXPLO_SECRET_FILE"
    set +a

    : "${CONTROL_DB_PASSWORD:?missing control database password in persistent secrets}"
    : "${PROVISIONER_DB_PASSWORD:?missing provisioner password in persistent secrets}"
    : "${EXPLO_TENANT_MASTER_KEY:?missing tenant master key in persistent secrets}"

    CONTROL_DB_DSN="explo_control:${CONTROL_DB_PASSWORD}@tcp(mariadb:3306)/explo_control?parseTime=true"
    DB_PROVISIONER_DSN="explo_provisioner:${PROVISIONER_DB_PASSWORD}@tcp(mariadb:3306)/mysql?parseTime=true"
    export CONTROL_DB_DSN DB_PROVISIONER_DSN EXPLO_TENANT_MASTER_KEY
fi

PUID="${PUID:-0}"
PGID="${PGID:-0}"


# Update yt-dlp on startup
pip install --disable-pip-version-check --root-user-action=ignore --no-cache-dir --upgrade  yt-dlp
# Clear crontabs
crontab -r

# Update yt-dlp periodically
YTDLP_UPDATE="${YTDLP_UPDATE:-59 23 * * *}"
echo "$YTDLP_UPDATE echo 'Updating yt-dlp...' && pip install --disable-pip-version-check --root-user-action=ignore --no-cache-dir --upgrade yt-dlp >> /proc/1/fd/1 2>&1" >> /etc/crontabs/root
echo "[setup] Registered yt-dlp update job"
echo "        Schedule: $YTDLP_UPDATE"

if [ "$PUID" != "0" ] || [ "$PGID" != "0" ]; then
    groupmod -o -g "$PGID" explo
    usermod -o -u "$PUID" explo
    RUN_USER="explo"
    RUNNER="su-exec explo"
else
    echo "[setup] WARN: running as root. Consider defining PUID & PGID in docker-compose to run as a non-root user"
    RUN_USER="root"
    RUNNER=""
fi

mkdir -p /opt/explo
if [ "$RUN_USER" != "root" ]; then 
  chown -R explo:explo /opt/explo
fi

# If the config path is mounted as a directory, use the .env file inside it.
WEB_ENV_PATH="${WEB_ENV_PATH:-/opt/explo/.env}"
WEB_ADDR="${WEB_ADDR:-:7288}"
if [ -d "$WEB_ENV_PATH" ]; then
    WEB_ENV_PATH="$WEB_ENV_PATH/.env"
    echo "[setup] Config path is a directory, using $WEB_ENV_PATH"
fi

echo "[setup] Initializing cron jobs..."

# Load *_SCHEDULE and *_FLAGS from .env if not already set in the environment.
# This allows the web UI to configure schedules by writing to the .env file.
_cfg="${WEB_ENV_PATH:-/opt/explo/.env}"

# In hosted multi-user mode, user schedules are registered by the tenant-aware
# server scheduler. Never load the deployment's legacy .env schedules or run
# EXECUTE_ON_START against a shared process-wide configuration.
MULTI_USER_MODE="${CONTROL_DB_DSN:-}"
if [ -z "$MULTI_USER_MODE" ] && [ -f "$_cfg" ]; then
  MULTI_USER_MODE=$(sed -n 's/^[[:space:]]*CONTROL_DB_DSN[[:space:]]*=[[:space:]]*//p' "$_cfg" | tail -n 1 | tr -d "\"'" | sed 's/[[:space:]]*$//')
fi
if [ -n "$MULTI_USER_MODE" ]; then
  echo "[setup] Multi-user mode enabled; tenant schedules are managed by Explo."
  crond -l 2
  echo "[setup] Web UI address: $WEB_ADDR"
  cd /opt/explo
  exec $RUNNER env WEB_UI=true WEB_ENV_PATH="$WEB_ENV_PATH" WEB_ADDR="$WEB_ADDR" ./explo --config "$WEB_ENV_PATH"
fi
if [ -f "$_cfg" ]; then
  while IFS= read -r _line; do
    case "$_line" in \#*|'') continue ;; esac
    _key="${_line%%=*}"
    case "$_key" in
      *_SCHEDULE|*_FLAGS)
        if [ -z "$(printenv "$_key" 2>/dev/null)" ]; then
          export "$_key=${_line#*=}"
        fi
        ;;
    esac
  done < "$_cfg"
fi


# $CRON_SHCEDULE was deprecated in v0.11.0, keeping this block for backwards compatibility
if [ -n "$CRON_SCHEDULE" ]; then
    echo "$CRON_SCHEDULE cd /opt/explo && $RUNNER ./explo --config \"$_cfg\" >> /proc/1/fd/1 2>&1" >> /etc/crontabs/root
    chmod 600 /etc/crontabs/root
    echo "[setup] Registered single CRON_SCHEDULE job: $CRON_SCHEDULE"
fi

# Loop over all *_SCHEDULE environment variables
for var in $(env | grep "_SCHEDULE=" | cut -d= -f1); do
  job="${var%_SCHEDULE}"                     # Job name (e.g WEEKLY_EXPLORATION)
  schedule="$(printenv "$var")"              # Cron schedule
  flags_var="${job}_FLAGS"
  flags="$(printenv "$flags_var")"           # e.g. --playlist weekly-exploration

  if [ -z "$schedule" ]; then
    echo "[setup] Skipping $job: schedule is empty"
    continue
  fi

  # Default: just run explo if flags are empty
  cmd="cd /opt/explo && $RUNNER ./explo --config \"$_cfg\" $flags >> /proc/1/fd/1 2>&1"

  echo "$schedule $cmd" >> /etc/crontabs/root
  echo "[setup] Registered job: $job"
  echo "        Schedule: $schedule"
  echo "        Command : ./explo --config $_cfg $flags"
done

chmod 600 /etc/crontabs/root

echo "[setup] Starting cron..."

if [ "$EXECUTE_ON_START" = "true" ]; then
    echo "[setup] Executing startup task..."  
    cd /opt/explo && $RUNNER ./explo --config "$_cfg" $START_FLAGS
    
fi
crond -l 2
echo "[setup] Web UI address: $WEB_ADDR"
cd /opt/explo
exec $RUNNER env WEB_UI=true WEB_ENV_PATH="$WEB_ENV_PATH" WEB_ADDR="$WEB_ADDR" ./explo --config "$WEB_ENV_PATH"
