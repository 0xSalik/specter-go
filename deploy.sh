#!/usr/bin/env bash
# Specter one-click deploy script.
#
#   ./deploy.sh                     install Docker (if needed), set up .env, build & start
#   ./deploy.sh --no-music          same, but skip the Lavalink music node (1 GB hosts)
#   ./deploy.sh --with-music        force-enable music even on a small host
#   curl -fsSL <url>/deploy.sh | bash   bootstrap: clones the repo, then runs itself
#   ./deploy.sh --check             preflight diagnostics only (changes nothing)
#   ./deploy.sh --dry-run           show the plan and exit
#   ./deploy.sh logs|status|down    manage an existing deployment
#
# Behaviour:
#   * Auto music mode from total RAM (<= 2 GB -> music OFF, no JVM). An
#     existing .env's MUSIC_ENABLED is respected on re-runs; --with-music /
#     --no-music always win. Fresh installs get generated secrets.
#   * On Linux with <= 2 GB RAM and no swap, creates a swap file (opt out
#     with --no-swap) so the Docker build does not OOM.
#   * Idempotent: safe to re-run for updates. Never overwrites an existing
#     .env silently — it backs it up first and keeps existing secrets
#     (rotating POSTGRES_PASSWORD after first boot would break the DB).
#   * Fails fast with logs dumped when the stack does not become healthy.
set -Eeuo pipefail

# --------------------------------------------------------------------------
# Constants / globals
# --------------------------------------------------------------------------
VERSION="1.0.0"
DEFAULT_REPO_URL="https://github.com/0xSalik/specter.git"
# Capture the caller's MUSIC_ENABLED before any script variable shadows it.
MUSIC_ENABLED_ENV="${MUSIC_ENABLED:-}"

SUBCOMMAND="${1:-deploy}"
case "$SUBCOMMAND" in
  deploy|check|down|logs|status) if [[ $# -gt 0 ]]; then shift; fi ;;
  -*) SUBCOMMAND="deploy" ;;
  *) echo "deploy.sh: unknown subcommand '$SUBCOMMAND' (expected deploy|check|down|logs|status)" >&2; exit 2 ;;
esac

# Options (defaults; parsed below)
FLAG_MUSIC=""            # "" = auto/existing, "true" / "false" = forced
ASSUME_YES=0
NONINTERACTIVE=0
NO_SWAP=0
SWAP_MB=2048
SKIP_INSTALL=0
DRY_RUN=0
HOST_PORT_FLAG=""
DOMAIN_FLAG=""
REDIRECT_URI_FLAG=""
TOKEN_FLAG=""
CLIENT_ID_FLAG=""
CLIENT_SECRET_FLAG=""
ENV_FILE_INPUT=""
PROJECT_NAME="specter"
HEALTH_TIMEOUT=180
BUILD_NO_CACHE=0

# Detected / derived state
SCRIPT_DIR=""
ENV_FILE=""
ENV_EXISTED=0
TOTAL_RAM_MB=0
MUSIC_ENABLED=""
COMPOSE_CMD=()
SUDO=""
LOCK_DIR=""
TMPDIR_WORK=""

# --------------------------------------------------------------------------
# Logging helpers
# --------------------------------------------------------------------------
if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
  C_RESET=$'\033[0m'; C_BOLD=$'\033[1m'; C_RED=$'\033[31m'
  C_GREEN=$'\033[32m'; C_YELLOW=$'\033[33m'; C_BLUE=$'\033[34m'
else
  C_RESET=""; C_BOLD=""; C_RED=""; C_GREEN=""; C_YELLOW=""; C_BLUE=""
fi

log()  { printf '%s %s[INFO]%s  %s\n' "$(date '+%H:%M:%S')" "$C_BLUE" "$C_RESET" "$*"; }
warn() { printf '%s %s[WARN]%s  %s\n' "$(date '+%H:%M:%S')" "$C_YELLOW" "$C_RESET" "$*" >&2; }
err()  { printf '%s %s[ERROR]%s %s\n' "$(date '+%H:%M:%S')" "$C_RED" "$C_RESET" "$*" >&2; }
die()  { err "$*"; exit 1; }
ok()   { printf '%s %s[ OK ]%s  %s\n' "$(date '+%H:%M:%S')" "$C_GREEN" "$C_RESET" "$*"; }

on_error() {
  # NOTE: no `local` here — at top level it is an error, which used to kill
  # this handler silently and made failures look like "nothing happened".
  _specter_rc=$?
  err "deploy failed (exit $_specter_rc) at line ${BASH_LINENO:-?}"
  err "Re-run with more verbosity:  bash -x deploy.sh ${ORIG_ARGS:-}"
  err "If the stack came up partially, inspect it with:  ./deploy.sh logs"
  exit "$_specter_rc"
}
trap on_error ERR

cleanup() {
  if [[ -n "$LOCK_DIR" && -d "$LOCK_DIR" ]]; then rm -rf "$LOCK_DIR" 2>/dev/null || true; fi
  if [[ -n "$TMPDIR_WORK" && -d "$TMPDIR_WORK" ]]; then rm -rf "$TMPDIR_WORK" 2>/dev/null || true; fi
}
trap cleanup EXIT

usage() {
  cat <<EOF
Specter deploy script v$VERSION

Usage:
  ./deploy.sh [options]              Deploy / update the full stack
  ./deploy.sh check                  Preflight diagnostics (read-only)
  ./deploy.sh logs                   Tail specter logs
  ./deploy.sh status                 Show container status
  ./deploy.sh down                   Stop the stack (data volume is kept)

Options:
  --with-music                       Enable music (Lavalink). Default: auto by RAM
  --no-music                         Disable music entirely (no JVM; fits 1 GB)
  --music=true|false                 Same as above
  --port N                           Host port for the dashboard (default 8080)
  --domain host                      Set redirect URI to https://host/auth/callback
  --redirect-uri URL                 Discord OAuth redirect URI
  --discord-token T                  Discord bot token ( prefer env DISCORD_TOKEN )
  --discord-client-id ID             Discord application/client ID
  --discord-client-secret S          Discord client secret (prefer env var)
  --env-file PATH                    Path to .env (default ./.env in the repo)
  --project-name NAME                Compose project name (default specter)
  --non-interactive, -y              Never prompt; fail if required values are missing
  --skip-docker-install              Fail instead of installing Docker if missing
  --no-swap                          Do not create a swap file on small Linux hosts
  --swap-size MB                     Swap size if created (default 2048)
  --health-timeout SECS              Seconds to wait for /health (default 180)
  --no-cache-build                   docker build --no-cache
  --dry-run                          Print the plan (RAM tier, music mode, compose cmd) and exit
  -h, --help                         This help

Environment overrides: DISCORD_TOKEN, DISCORD_CLIENT_ID, DISCORD_CLIENT_SECRET,
DISCORD_REDIRECT_URI, MUSIC_ENABLED, SPECTER_REPO_URL, SPECTER_DIR.

Examples:
  ./deploy.sh                                  # auto: music off on <=2GB, on above
  ./deploy.sh --no-music --port 8080           # explicit low-memory deploy
  DISCORD_TOKEN=... ./deploy.sh -y             # unattended (secrets via env)
EOF
}

# --------------------------------------------------------------------------
# Argument parsing
# --------------------------------------------------------------------------
ORIG_ARGS="$*"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --with-music) FLAG_MUSIC="true" ;;
    --no-music) FLAG_MUSIC="false" ;;
    --music=*) FLAG_MUSIC="${1#*=}" ;;
    --music) shift; [[ $# -gt 0 ]] || die "--music requires a value"; FLAG_MUSIC="$1" ;;
    --port) shift; [[ $# -gt 0 ]] || die "--port requires a value"; HOST_PORT_FLAG="$1" ;;
    --port=*) HOST_PORT_FLAG="${1#*=}" ;;
    --domain) shift; [[ $# -gt 0 ]] || die "--domain requires a value"; DOMAIN_FLAG="$1" ;;
    --domain=*) DOMAIN_FLAG="${1#*=}" ;;
    --redirect-uri) shift; [[ $# -gt 0 ]] || die "--redirect-uri requires a value"; REDIRECT_URI_FLAG="$1" ;;
    --redirect-uri=*) REDIRECT_URI_FLAG="${1#*=}" ;;
    --discord-token) shift; [[ $# -gt 0 ]] || die "--discord-token requires a value"; TOKEN_FLAG="$1" ;;
    --discord-token=*) TOKEN_FLAG="${1#*=}" ;;
    --discord-client-id) shift; [[ $# -gt 0 ]] || die "--discord-client-id requires a value"; CLIENT_ID_FLAG="$1" ;;
    --discord-client-id=*) CLIENT_ID_FLAG="${1#*=}" ;;
    --discord-client-secret) shift; [[ $# -gt 0 ]] || die "--discord-client-secret requires a value"; CLIENT_SECRET_FLAG="$1" ;;
    --discord-client-secret=*) CLIENT_SECRET_FLAG="${1#*=}" ;;
    --env-file) shift; [[ $# -gt 0 ]] || die "--env-file requires a value"; ENV_FILE_INPUT="$1" ;;
    --env-file=*) ENV_FILE_INPUT="${1#*=}" ;;
    --project-name) shift; [[ $# -gt 0 ]] || die "--project-name requires a value"; PROJECT_NAME="$1" ;;
    --project-name=*) PROJECT_NAME="${1#*=}" ;;
    --swap-size) shift; [[ $# -gt 0 ]] || die "--swap-size requires a value"; SWAP_MB="$1" ;;
    --swap-size=*) SWAP_MB="${1#*=}" ;;
    --health-timeout) shift; [[ $# -gt 0 ]] || die "--health-timeout requires a value"; HEALTH_TIMEOUT="$1" ;;
    --health-timeout=*) HEALTH_TIMEOUT="${1#*=}" ;;
    --non-interactive) NONINTERACTIVE=1 ;;
    -y|--yes) ASSUME_YES=1; NONINTERACTIVE=1 ;;
    --skip-docker-install) SKIP_INSTALL=1 ;;
    --no-swap) NO_SWAP=1 ;;
    --no-cache-build) BUILD_NO_CACHE=1 ;;
    --dry-run) DRY_RUN=1 ;;
    -h|--help) usage; exit 0 ;;
    *) err "unknown option: $1"; usage >&2; exit 2 ;;
  esac
  if [[ $# -gt 0 ]]; then shift; fi
done

case "$FLAG_MUSIC" in ""|true|false) ;; *) die "--music must be true or false (got '$FLAG_MUSIC')" ;; esac
case "$SWAP_MB" in ''|*[!0-9]*) die "--swap-size must be a number of MB" ;; esac
case "$HEALTH_TIMEOUT" in ''|*[!0-9]*) die "--health-timeout must be seconds" ;; esac
case "$HOST_PORT_FLAG" in ''|*[!0-9]*) [[ -z "$HOST_PORT_FLAG" ]] || die "--port must be a number" ;; esac
[[ "$PROJECT_NAME" =~ ^[a-zA-Z0-9_-]+$ ]] || die "--project-name may only contain letters, digits, '_' and '-'"
if [[ -n "$HOST_PORT_FLAG" ]] && { (( HOST_PORT_FLAG < 1 )) || (( HOST_PORT_FLAG > 65535 )); }; then
  die "--port must be between 1 and 65535"
fi

# --------------------------------------------------------------------------
# Bootstrap: `curl ... | bash` mode clones the repo and re-executes there.
# --------------------------------------------------------------------------
bootstrap_if_needed() {
  local src="${BASH_SOURCE[0]:-}"
  if [[ -n "$src" && "$src" != "-" && -f "$src" ]]; then
    SCRIPT_DIR="$(cd "$(dirname "$src")" && pwd)"
    return 0
  fi
  # Running from stdin / piped: fall back to BASH_SOURCE-less execution.
  log "Bootstrapping Specter from a piped script…"
  local repo_url="${SPECTER_REPO_URL:-$DEFAULT_REPO_URL}"
  local target="${SPECTER_DIR:-$PWD/specter}"
  command -v git >/dev/null 2>&1 || die "git is required for the piped bootstrap. Install git, or clone manually: git clone $repo_url specter && cd specter && ./deploy.sh"
  if [[ -d "$target/.git" ]]; then
    log "Repo already present at $target — pulling latest (ff-only)…"
    git -C "$target" pull --ff-only || warn "git pull failed; continuing with the local copy"
  elif [[ -e "$target" ]]; then
    die "$target exists and is not a git checkout. Set SPECTER_DIR to another path."
  else
    git clone --depth 1 "$repo_url" "$target" || die "git clone failed"
  fi
  # Rebuild argv: subcommand + ORIG_ARGS (already-consumed $# is lost under pipe)
  # shellcheck disable=SC2086
  exec bash "$target/deploy.sh" $SUBCOMMAND $ORIG_ARGS
}

resolve_paths() {
  if [[ -n "$ENV_FILE_INPUT" ]]; then
    case "$ENV_FILE_INPUT" in
      /*) ENV_FILE="$ENV_FILE_INPUT" ;;
      *) ENV_FILE="$PWD/$ENV_FILE_INPUT" ;;
    esac
  else
    ENV_FILE="$SCRIPT_DIR/.env"
  fi
  if [[ -f "$ENV_FILE" ]]; then ENV_EXISTED=1; else ENV_EXISTED=0; fi
}

# --------------------------------------------------------------------------
# Small system helpers
# --------------------------------------------------------------------------
os_name() { uname -s 2>/dev/null || echo unknown; }

detect_ram_mb() {
  local kb=""
  if [[ -r /proc/meminfo ]]; then
    kb="$(awk '/^MemTotal:/{print $2}' /proc/meminfo 2>/dev/null || true)"
    if [[ -n "$kb" ]]; then TOTAL_RAM_MB=$(( kb / 1024 )); return 0; fi
  fi
  if command -v sysctl >/dev/null 2>&1; then
    local bytes
    bytes="$(sysctl -n hw.memsize 2>/dev/null || true)"
    if [[ -n "$bytes" && "$bytes" != "0" ]]; then TOTAL_RAM_MB=$(( bytes / 1048576 )); return 0; fi
  fi
  if command -v free >/dev/null 2>&1; then
    local m
    m="$(free -m 2>/dev/null | awk '/^Mem:/{print $2}' || true)"
    if [[ -n "$m" ]]; then TOTAL_RAM_MB="$m"; return 0; fi
  fi
  TOTAL_RAM_MB=0
}

disk_free_mb() {
  local dir="${1:-$SCRIPT_DIR}"
  df -Pm "$dir" 2>/dev/null | awk 'NR==2{print $4}'
}

setup_sudo() {
  SUDO=""
  if [[ "$(id -u)" -eq 0 ]]; then return 0; fi
  if command -v sudo >/dev/null 2>&1; then SUDO="sudo"; fi
}

require_root_capable() {
  if [[ "$(id -u)" -ne 0 && -z "$SUDO" ]]; then
    die "This step needs root (or sudo). Re-run as root or install sudo."
  fi
}

pkg_install() {
  # pkg_install <cmd...> — distro-agnostic best-effort package install (Linux)
  require_root_capable
  local pm=""
  if command -v apt-get >/dev/null 2>&1; then pm="apt-get"; $SUDO apt-get update -qq || true
  elif command -v dnf >/dev/null 2>&1; then pm="dnf"; $SUDO dnf makecache -q || true
  elif command -v yum >/dev/null 2>&1; then pm="yum"; $SUDO yum makecache -q || true
  elif command -v apk >/dev/null 2>&1; then pm="apk"
  else die "no supported package manager found (apt-get/dnf/yum/apk)"; fi
  case "$pm" in
    apt-get) $SUDO apt-get install -y -qq "$@" ;;
    dnf) $SUDO dnf install -y -q "$@" ;;
    yum) $SUDO yum install -y -q "$@" ;;
    apk) $SUDO apk add --no-cache "$@" ;;
  esac
}

ensure_tools() {
  # Tools used by the script itself (not the stack). Linux: install if missing.
  local missing=()
  for c in curl openssl awk sed grep df; do
    command -v "$c" >/dev/null 2>&1 || missing+=("$c")
  done
  if [[ ${#missing[@]} -eq 0 ]]; then return 0; fi
  if [[ "$(os_name)" != "Linux" ]]; then
    die "missing tools (${missing[*]}). Install them first (e.g. Xcode CLT: xcode-select --install)."
  fi
  [[ "$SKIP_INSTALL" -eq 0 ]] || die "missing tools (${missing[*]}) and --skip-docker-install was given"
  log "Installing missing tools: ${missing[*]}"
  # curl needs ca-certificates to verify the Docker download over HTTPS.
  pkg_install curl ca-certificates openssl gawk sed grep coreutils || pkg_install curl openssl || true
  for c in curl openssl; do
    command -v "$c" >/dev/null 2>&1 || die "failed to install tool: $c"
  done
}

http_ok() {
  local url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 5 "$url" >/dev/null 2>&1
  elif command -v wget >/dev/null 2>&1; then
    wget -qO- --timeout=5 "$url" >/dev/null 2>&1
  else
    return 1
  fi
}

gen_secret() {
  # 64 hex chars; fall back to /dev/urandom if openssl misbehaves.
  local s=""
  if command -v openssl >/dev/null 2>&1; then
    s="$(openssl rand -hex 32 2>/dev/null || true)"
  fi
  if [[ -z "$s" ]]; then
    s="$(od -An -N32 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n' || true)"
  fi
  [[ -n "$s" ]] || die "could not generate a random secret"
  printf '%s' "$s"
}

confirm() {
  # confirm "question" — default yes; non-interactive or --yes auto-accepts.
  local q="$1"
  if [[ "$NONINTERACTIVE" -eq 1 || "$ASSUME_YES" -eq 1 ]]; then return 0; fi
  if [[ ! -t 0 ]]; then
    warn "not a TTY; assuming yes to: $q"
    return 0
  fi
  local ans=""
  read -r -p "$q [Y/n] " ans || true
  case "$ans" in n|N|no|NO) return 1 ;; *) return 0 ;; esac
}

retry() {
  # retry <attempts> <cmd...>
  local attempts="$1"; shift
  local n=1
  until "$@"; do
    if [[ "$n" -ge "$attempts" ]]; then return 1; fi
    warn "attempt $n/$attempts failed: $* — retrying in $((n * 5))s"
    sleep $(( n * 5 ))
    n=$(( n + 1 ))
  done
}

# --------------------------------------------------------------------------
# Docker / Compose installation (Linux). macOS: Docker Desktop must exist.
# --------------------------------------------------------------------------
docker_present() { command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; }
docker_cli_present() { command -v docker >/dev/null 2>&1; }
compose_version_ok() {
  docker_cli_present && docker compose version >/dev/null 2>&1
}

standalone_compose_v2() {
  command -v docker-compose >/dev/null 2>&1 || return 1
  local v=""
  v="$(docker-compose version --short 2>/dev/null || true)"
  [[ -n "$v" ]] || v="$(docker-compose version 2>/dev/null || true)"
  case "$v" in
    v[2-9]*|[2-9]*) return 0 ;;
    *"Compose version v[2-9]"*) return 0 ;;
    *) return 1 ;;
  esac
}

detect_compose() {
  if compose_version_ok; then COMPOSE_CMD=(docker compose); return 0; fi
  if standalone_compose_v2; then COMPOSE_CMD=(docker-compose); return 0; fi
  return 1
}

install_docker_linux() {
  require_root_capable
  if command -v apk >/dev/null 2>&1 && ! command -v apt-get >/dev/null 2>&1 && ! command -v dnf >/dev/null 2>&1 && ! command -v yum >/dev/null 2>&1; then
    log "Installing Docker via apk…"
    pkg_install docker docker-cli-compose openrc || die "apk install docker failed"
    rc-service docker start >/dev/null 2>&1 || service docker start >/dev/null 2>&1 || true
    return 0
  fi
  log "Installing Docker Engine (official get.docker.com script)…"
  local tmp="$TMPDIR_WORK/get-docker.sh"
  curl -fsSL https://get.docker.com -o "$tmp" || die "download of get.docker.com failed"
  [[ -s "$tmp" ]] || die "downloaded get.docker.com script is empty"
  grep -q "docker" "$tmp" || die "downloaded installer does not look like the Docker script; refusing to run it"
  $SUDO sh "$tmp" || die "Docker installer failed"
}

install_compose_linux() {
  log "Installing Docker Compose plugin…"
  if command -v apt-get >/dev/null 2>&1; then
    $SUDO apt-get update -qq || true
    $SUDO apt-get install -y -qq docker-compose-plugin && return 0 || true
    $SUDO apt-get install -y -qq docker-compose-v2 && return 0 || warn "apt compose packages failed; trying standalone binary"
  elif command -v dnf >/dev/null 2>&1; then
    $SUDO dnf install -y -q docker-compose-plugin && return 0 || warn "dnf docker-compose-plugin failed; trying standalone binary"
  elif command -v yum >/dev/null 2>&1; then
    $SUDO yum install -y -q docker-compose-plugin && return 0 || warn "yum docker-compose-plugin failed; trying standalone binary"
  fi
  # Standalone docker-compose binary fallback.
  require_root_capable
  local arch res ver tmp
  arch="$(uname -m)"
  case "$arch" in
    x86_64|amd64) res="linux-x86_64" ;;
    aarch64|arm64) res="linux-aarch64" ;;
    *) die "unsupported architecture for standalone compose: $arch" ;;
  esac
  ver="$(curl -fsSL https://api.github.com/repos/docker/compose/releases/latest 2>/dev/null | grep -o '"tag_name": *"[^"]*"' | head -1 | sed 's/.*"\(v[^"]*\)"/\1/' || true)"
  [[ -n "$ver" ]] || die "could not determine latest docker-compose version"
  tmp="$TMPDIR_WORK/docker-compose"
  curl -fsSL "https://github.com/docker/compose/releases/download/$ver/docker-compose-$res" -o "$tmp" || die "docker-compose download failed"
  $SUDO install -m 0755 "$tmp" /usr/local/bin/docker-compose || die "installing docker-compose binary failed"
  hash -r 2>/dev/null || true
}

start_docker() {
  if docker_present; then return 0; fi
  if [[ "$(os_name)" == "Linux" ]]; then
    if command -v systemctl >/dev/null 2>&1; then
      $SUDO systemctl enable --now docker >/dev/null 2>&1 || true
    fi
    if ! docker_present && command -v service >/dev/null 2>&1; then
      $SUDO service docker start >/dev/null 2>&1 || true
    fi
    if ! docker_present && command -v rc-service >/dev/null 2>&1; then
      $SUDO rc-service docker start >/dev/null 2>&1 || true
    fi
  fi
  local i
  for i in $(seq 1 15); do
    if docker_present; then return 0; fi
    sleep 2
  done
  return 1
}

ensure_docker() {
  # ensure_docker — make `docker compose` invocations possible, or die clearly.
  if docker_present; then
    log "Docker is running ($(docker --version 2>/dev/null | awk '{print $3}' | tr -d ','))"
  elif docker_cli_present; then
    warn "Docker CLI found but the daemon is not responding — trying to start it…"
    start_docker || die "Docker daemon is not running and could not be started. Start it (systemctl start docker / open Docker Desktop), then re-run."
    log "Docker daemon started"
  else
    if [[ "$SKIP_INSTALL" -eq 1 ]]; then die "Docker is not installed and --skip-docker-install was given."; fi
    if [[ "$(os_name)" == "Linux" ]]; then
      confirm "Docker is not installed. Install Docker Engine now?" || die "Docker installation declined."
      install_docker_linux
      start_docker || die "Docker installed but the daemon did not start."
    elif [[ "$(os_name)" == "Darwin" ]]; then
      die "Docker is not installed. Install Docker Desktop (https://docs.docker.com/desktop/) or use colima, then re-run."
    else
      die "Unsupported OS '$(os_name)' for automatic Docker installation. Install Docker manually, then re-run."
    fi
  fi
  if ! detect_compose; then
    if [[ "$SKIP_INSTALL" -eq 1 ]]; then die "Docker Compose v2 is not available and --skip-docker-install was given."; fi
    if [[ "$(os_name)" == "Linux" ]]; then
      confirm "Docker Compose v2 plugin not found. Install it now?" || die "Compose installation declined."
      install_compose_linux
      detect_compose || die "Docker Compose still not available after install attempt."
    else
      die "Docker Compose v2 plugin not found. Update Docker Desktop / install the compose plugin, then re-run."
    fi
  fi
  log "Compose: ${COMPOSE_CMD[*]} ($( "${COMPOSE_CMD[@]}" version --short 2>/dev/null || echo unknown))"
}

# --------------------------------------------------------------------------
# Swap (Linux, low RAM only)
# --------------------------------------------------------------------------
swap_total_mb() {
  local m=0
  if [[ -r /proc/meminfo ]]; then
    m="$(awk '/^SwapTotal:/{print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 0)"
  fi
  printf '%s' "${m:-0}"
}

ensure_swap() {
  [[ "$(os_name)" == "Linux" ]] || return 0
  [[ "$NO_SWAP" -eq 0 ]] || { log "Swap creation skipped (--no-swap)"; return 0; }
  (( TOTAL_RAM_MB > 0 && TOTAL_RAM_MB <= 2048 )) || return 0
  local cur; cur="$(swap_total_mb)"
  if (( cur > 0 )); then log "Swap already present (${cur} MB)"; return 0; fi
  local free_mb; free_mb="$(disk_free_mb / 2>/dev/null || echo 0)"
  local size="$SWAP_MB"
  if (( free_mb > 0 && free_mb - 512 < size )); then
    size=$(( free_mb - 512 ))
    if (( size < 256 )); then warn "Not enough disk for swap (free ${free_mb} MB); continuing without swap"; return 0; fi
    warn "Reducing swap to ${size} MB to leave 512 MB of disk free"
  fi
  confirm "Low RAM detected (${TOTAL_RAM_MB} MB) and no swap. Create a ${size} MB swap file? [helps the Docker build]" || { warn "Swap declined; the build may OOM on this host"; return 0; }
  require_root_capable
  log "Creating swap file /swapfile (${size} MB)…"
  if [[ -f /swapfile ]]; then
    $SUDO chmod 600 /swapfile || true
    $SUDO mkswap /swapfile >/dev/null 2>&1 || true
  else
    if ! $SUDO fallocate -l "${size}M" /swapfile 2>/dev/null; then
      $SUDO dd if=/dev/zero of=/swapfile bs=1M count="$size" status=none || { warn "swap creation failed (dd); continuing without swap"; return 0; }
    fi
    $SUDO chmod 600 /swapfile || true
    $SUDO mkswap /swapfile >/dev/null || { warn "mkswap failed; continuing without swap"; $SUDO rm -f /swapfile || true; return 0; }
  fi
  $SUDO swapon /swapfile || { warn "swapon failed; continuing without swap"; return 0; }
  if [[ -w /etc/fstab ]] || [[ -n "$SUDO" ]]; then
    $SUDO sh -c 'grep -q "^/swapfile" /etc/fstab 2>/dev/null || echo "/swapfile none swap sw 0 0" >> /etc/fstab' || true
  fi
  ok "Swap enabled (${size} MB, persisted in /etc/fstab)"
}

# --------------------------------------------------------------------------
# .env handling
# --------------------------------------------------------------------------
env_get() {
  # env_get <file> <key> -> value (last occurrence), empty if absent
  local file="$1" key="$2"
  [[ -f "$file" ]] || return 0
  local v
  v="$(grep -E "^${key}=" "$file" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)"
  # Trim surrounding whitespace and one pair of surrounding quotes.
  v="${v%$'\r'}"
  v="$(printf '%s' "$v" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
  case "$v" in
    \"*\") v="${v#\"}"; v="${v%\"}" ;;
    \'*\') v="${v#\'}"; v="${v%\'}" ;;
  esac
  printf '%s' "$v"
}

env_set() {
  # env_set <file> <key> <value> — replace-or-append, safely for any value.
  local file="$1" key="$2" value="$3"
  local tmp; tmp="$(mktemp "${file}.tmp.XXXXXX")"
  DEPLOY_VALUE="$value" awk -v k="$key" '
    BEGIN { v = ENVIRON["DEPLOY_VALUE"]; found = 0 }
    {
      line = $0
      sub(/\r$/, "", line)
      if (line ~ ("^" k "=")) { if (!found) { print k "=" v; found = 1 }; next }
      print
    }
    END { if (!found) print k "=" v }
  ' "$file" > "$tmp"
  cat "$tmp" > "$file"
  rm -f "$tmp"
}

env_has_key() { [[ -f "$1" ]] && grep -qE "^$2=" "$1" 2>/dev/null; }

backup_env() {
  [[ -f "$ENV_FILE" ]] || return 0
  local bak="${ENV_FILE}.bak.$(date '+%Y%m%d%H%M%S')"
  cp -p "$ENV_FILE" "$bak" && log "Backed up existing .env -> $bak"
}

prepare_env_file() {
  mkdir -p "$(dirname "$ENV_FILE")"
  if [[ ! -f "$ENV_FILE" ]]; then
    if [[ -f "$SCRIPT_DIR/.env.example" ]]; then
      cp "$SCRIPT_DIR/.env.example" "$ENV_FILE"
      log "Created .env from .env.example"
    else
      die "$ENV_FILE missing and no .env.example found in $SCRIPT_DIR"
    fi
    ENV_EXISTED=0
  else
    backup_env
    ENV_EXISTED=1
  fi
  chmod 600 "$ENV_FILE" 2>/dev/null || true
}

resolve_music_mode() {
  # Precedence: explicit flag > exported env > existing .env (re-runs only) > RAM auto.
  if [[ -n "$FLAG_MUSIC" ]]; then
    MUSIC_ENABLED="$FLAG_MUSIC"; log "Music mode: forced $MUSIC_ENABLED (--with/--no-music)"; return 0
  fi
  if [[ -n "${MUSIC_ENABLED_ENV:-}" ]]; then
    MUSIC_ENABLED="$(printf '%s' "$MUSIC_ENABLED_ENV" | tr '[:upper:]' '[:lower:]')"
    case "$MUSIC_ENABLED" in
      1|yes|on|true) MUSIC_ENABLED="true" ;;
      0|no|off|false) MUSIC_ENABLED="false" ;;
      *) die "MUSIC_ENABLED env must be true/false (got '$MUSIC_ENABLED_ENV')" ;;
    esac
    log "Music mode: from environment MUSIC_ENABLED=$MUSIC_ENABLED"; return 0
  fi
  if [[ "$ENV_EXISTED" -eq 1 ]] && env_has_key "$ENV_FILE" "MUSIC_ENABLED"; then
    local existing; existing="$(env_get "$ENV_FILE" MUSIC_ENABLED | tr '[:upper:]' '[:lower:]')"
    case "$existing" in
      true|1|yes|on|false|0|no|off|"") : ;;
      *) existing="" ;;
    esac
    if [[ -n "$existing" ]]; then
      case "$existing" in 1|yes|on) MUSIC_ENABLED="true" ;; 0|no|off) MUSIC_ENABLED="false" ;; *) MUSIC_ENABLED="$existing" ;; esac
      log "Music mode: keeping existing .env MUSIC_ENABLED=$MUSIC_ENABLED (override with --with-music/--no-music)"
      return 0
    fi
  fi
  if (( TOTAL_RAM_MB > 0 && TOTAL_RAM_MB <= 2048 )); then
    MUSIC_ENABLED="false"
    log "Music mode: auto-OFF (${TOTAL_RAM_MB} MB RAM ≤ 2048 MB — the Lavalink JVM would not fit). Override with --with-music."
  else
    MUSIC_ENABLED="true"
    if (( TOTAL_RAM_MB > 0 )); then log "Music mode: auto-ON (${TOTAL_RAM_MB} MB RAM). Override with --no-music for a leaner host."
    else MUSIC_ENABLED="false"; warn "Could not detect total RAM; defaulting music OFF (safe). Override with --with-music."; fi
  fi
}

apply_memory_tier() {
  # Fresh .env files get tier-appropriate tuning; existing files keep user values.
  [[ "$ENV_EXISTED" -eq 0 ]] || return 0
  if (( TOTAL_RAM_MB > 0 && TOTAL_RAM_MB <= 1024 )); then
    env_set "$ENV_FILE" GOMEMLIMIT "256MiB"
    env_set "$ENV_FILE" DATABASE_MAX_CONNS "5"
    env_set "$ENV_FILE" PG_SHARED_BUFFERS "64MB"
    env_set "$ENV_FILE" PG_EFFECTIVE_CACHE_SIZE "256MB"
    log "Low-memory tuning applied (≤1 GB): GOMEMLIMIT=256MiB, DATABASE_MAX_CONNS=5, PG buffers halved"
  elif (( TOTAL_RAM_MB >= 4096 )); then
    env_set "$ENV_FILE" GOMEMLIMIT "1GiB"
    env_set "$ENV_FILE" PG_SHARED_BUFFERS "256MB"
    env_set "$ENV_FILE" PG_EFFECTIVE_CACHE_SIZE "2GB"
    log "Roomy-host tuning applied (≥4 GB): GOMEMLIMIT=1GiB, PG buffers raised"
  fi
}

prompt_value() {
  # prompt_value <env-key> <label> <current> <secret:0|1>
  local key="$1" label="$2" current="$3" secret="$4"
  if [[ -n "$current" ]]; then printf '%s' "$current"; return 0; fi
  if [[ "$NONINTERACTIVE" -eq 1 || ! -t 0 ]]; then printf '%s' ""; return 0; fi
  local ans=""
  if [[ "$secret" -eq 1 ]]; then
    read -r -s -p "$label: " ans || true; echo "" >&2
  else
    read -r -p "$label: " ans || true
  fi
  printf '%s' "${ans//[[:space:]]/}"
}

fill_secrets_and_identity() {
  local fresh=0
  [[ "$ENV_EXISTED" -eq 0 ]] && fresh=1

  # --- Discord identity (flag > env > .env > prompt) ---
  local token="${TOKEN_FLAG:-${DISCORD_TOKEN:-}}"
  [[ -n "$token" ]] || token="$(env_get "$ENV_FILE" DISCORD_TOKEN)"
  token="$(prompt_value DISCORD_TOKEN "Discord bot token" "$token" 1)"
  [[ -n "$token" ]] || die "DISCORD_TOKEN is required. Create it at https://discord.com/developers/applications -> Bot, then set it in $ENV_FILE or re-run with --discord-token / DISCORD_TOKEN env."
  env_set "$ENV_FILE" DISCORD_TOKEN "$token"

  local cid="${CLIENT_ID_FLAG:-${DISCORD_CLIENT_ID:-}}"
  [[ -n "$cid" ]] || cid="$(env_get "$ENV_FILE" DISCORD_CLIENT_ID)"
  cid="$(prompt_value DISCORD_CLIENT_ID "Discord client ID (OAuth2 tab)" "$cid" 0)"
  [[ -n "$cid" ]] || die "DISCORD_CLIENT_ID is required (Developer Portal -> OAuth2). Put it in $ENV_FILE or pass --discord-client-id."
  env_set "$ENV_FILE" DISCORD_CLIENT_ID "$cid"

  local csecret="${CLIENT_SECRET_FLAG:-${DISCORD_CLIENT_SECRET:-}}"
  [[ -n "$csecret" ]] || csecret="$(env_get "$ENV_FILE" DISCORD_CLIENT_SECRET)"
  csecret="$(prompt_value DISCORD_CLIENT_SECRET "Discord client secret" "$csecret" 1)"
  [[ -n "$csecret" ]] || die "DISCORD_CLIENT_SECRET is required (Developer Portal -> OAuth2). Put it in $ENV_FILE or pass --discord-client-secret."
  env_set "$ENV_FILE" DISCORD_CLIENT_SECRET "$csecret"

  # --- Redirect URI (flag > domain > env > .env > derived default) ---
  local port="${HOST_PORT_FLAG:-$(env_get "$ENV_FILE" DASHBOARD_HOST_PORT)}"
  [[ -n "$port" ]] || port=8080
  local redirect="${REDIRECT_URI_FLAG:-${DISCORD_REDIRECT_URI:-}}"
  if [[ -n "$DOMAIN_FLAG" ]]; then redirect="https://${DOMAIN_FLAG}/auth/callback"; fi
  [[ -n "$redirect" ]] || redirect="$(env_get "$ENV_FILE" DISCORD_REDIRECT_URI)"
  if [[ "$redirect" == "http://localhost:8080/auth/callback" && -n "$DOMAIN_FLAG" ]]; then
    redirect="https://${DOMAIN_FLAG}/auth/callback"
  fi
  if [[ -z "$redirect" ]]; then redirect="http://localhost:${port}/auth/callback"; fi
  # Only ask on a fresh install (interactive TTY): an existing .env keeps
  # its redirect URI untouched. Passing "" as current forces the prompt;
  # pressing Enter keeps the derived default.
  if [[ "$ENV_EXISTED" -eq 0 && -z "${REDIRECT_URI_FLAG:-}" && -z "${DISCORD_REDIRECT_URI:-}" && -z "$DOMAIN_FLAG" ]]; then
    local prompted
    prompted="$(prompt_value DISCORD_REDIRECT_URI "Discord redirect URI (Enter for $redirect)" "" 0)"
    if [[ -n "$prompted" ]]; then redirect="$prompted"; fi
  fi
  env_set "$ENV_FILE" DISCORD_REDIRECT_URI "$redirect"
  env_set "$ENV_FILE" DASHBOARD_HOST_PORT "$port"

  # --- Generated secrets ---
  local session_secret; session_secret="$(env_get "$ENV_FILE" DASHBOARD_SESSION_SECRET)"
  if [[ ${#session_secret} -lt 32 ]]; then
    if [[ "$fresh" -eq 1 || -z "$session_secret" ]]; then
      env_set "$ENV_FILE" DASHBOARD_SESSION_SECRET "$(gen_secret)"
      log "Generated DASHBOARD_SESSION_SECRET"
    else
      die "DASHBOARD_SESSION_SECRET in $ENV_FILE is ${#session_secret} chars (<32). Fix it (openssl rand -hex 32) or delete the line and re-run."
    fi
  fi

  if [[ "$fresh" -eq 1 ]]; then
    local pgpw; pgpw="$(env_get "$ENV_FILE" POSTGRES_PASSWORD)"
    if [[ -z "$pgpw" || "$pgpw" == "specter" ]]; then
      env_set "$ENV_FILE" POSTGRES_PASSWORD "$(gen_secret)"
      log "Generated POSTGRES_PASSWORD"
    fi
    local llpw; llpw="$(env_get "$ENV_FILE" LAVALINK_PASSWORD)"
    if [[ -z "$llpw" || "$llpw" == "youshallnotpass" ]]; then
      env_set "$ENV_FILE" LAVALINK_PASSWORD "$(gen_secret)"
      log "Generated LAVALINK_PASSWORD"
    fi
  else
    # Existing installs: never rotate DB/Lavalink passwords (would desync
    # from the initialized pgdata volume). Just warn about known defaults.
    local pgpw2; pgpw2="$(env_get "$ENV_FILE" POSTGRES_PASSWORD)"
    if [[ "$pgpw2" == "specter" ]]; then warn "POSTGRES_PASSWORD is still the default 'specter'. Change it BEFORE first boot only — after the DB volume exists it must match the volume. Fresh installs: delete the pgdata volume or set a password in $ENV_FILE now."; fi
  fi

  # --- Music mode + paired compose profile + memory-tier values ---
  env_set "$ENV_FILE" MUSIC_ENABLED "$MUSIC_ENABLED"
  if [[ "$MUSIC_ENABLED" == "true" ]]; then
    env_set "$ENV_FILE" COMPOSE_PROFILES "music"
    if (( TOTAL_RAM_MB > 0 && TOTAL_RAM_MB <= 2048 )); then
      # Forced music on a small host: shrink the JVM so it has a chance.
      env_set "$ENV_FILE" LAVALINK_JAVA_OPTIONS "-Xmx384m -Xms64m"
      env_set "$ENV_FILE" LAVALINK_MEM_LIMIT "512m"
      warn "Music forced ON with only ${TOTAL_RAM_MB} MB RAM and a shrunk Lavalink heap (384m/512m cap). Expect OOM risk under load."
    fi
  else
    env_set "$ENV_FILE" COMPOSE_PROFILES ""
    log "Music OFF: Lavalink services will not start (no JVM memory cost)."
  fi
  apply_memory_tier
  chmod 600 "$ENV_FILE" 2>/dev/null || true
}

validate_env() {
  local port; port="$(env_get "$ENV_FILE" DASHBOARD_HOST_PORT)"
  [[ -n "$port" ]] || port=8080
  case "$port" in ''|*[!0-9]*) die "DASHBOARD_HOST_PORT must be a number (got '$port')" ;; esac
  if (( port < 1 || port > 65535 )); then die "DASHBOARD_HOST_PORT out of range: $port"; fi

  local cid; cid="$(env_get "$ENV_FILE" DISCORD_CLIENT_ID)"
  case "$cid" in ''|*[!0-9]*) warn "DISCORD_CLIENT_ID '$cid' is not numeric — Discord application IDs are numeric; double-check it." ;; esac

  local redirect; redirect="$(env_get "$ENV_FILE" DISCORD_REDIRECT_URI)"
  case "$redirect" in
    http://*|https://*) : ;;
    *) die "DISCORD_REDIRECT_URI must start with http:// or https:// (got '$redirect')" ;;
  esac

  local secret; secret="$(env_get "$ENV_FILE" DASHBOARD_SESSION_SECRET)"
  (( ${#secret} >= 32 )) || die "DASHBOARD_SESSION_SECRET must be at least 32 characters"

  local maxc; maxc="$(env_get "$ENV_FILE" DATABASE_MAX_CONNS)"
  if [[ -n "$maxc" ]]; then
    case "$maxc" in ''|*[!0-9]*) die "DATABASE_MAX_CONNS must be a number (got '$maxc')" ;; esac
    if (( maxc < 1 || maxc > 100 )); then die "DATABASE_MAX_CONNS must be 1..100 (got $maxc)"; fi
  fi
  ok "Configuration validation passed"
}

# --------------------------------------------------------------------------
# Port busy check
# --------------------------------------------------------------------------
port_listening() {
  local p="$1"
  if command -v ss >/dev/null 2>&1; then
    ss -ltn 2>/dev/null | grep -qE "[:.]${p}[[:space:]]" && return 0
    ss -ltn 2>/dev/null | grep -qE "[:.]${p}$" && return 0
    return 1
  fi
  if command -v lsof >/dev/null 2>&1; then
    lsof -iTCP:"$p" -sTCP:LISTEN >/dev/null 2>&1 && return 0
    return 1
  fi
  # Last resort: bash TCP connect probe.
  (exec 3<>"/dev/tcp/127.0.0.1/$p") >/dev/null 2>&1 && { exec 3>&- 3<&-; return 0; }
  return 1
}

check_port_free() {
  local port="$1"
  port_listening "$port" || return 0
  # Is it already our own stack publishing this port? Then redeploy is fine.
  if docker_cli_present && docker ps --format '{{.Names}} {{.Ports}}' 2>/dev/null | grep -qE "^${PROJECT_NAME}-[^ ]+ .*[:.]${port}->"; then
    log "Port $port is already published by a running container (likely a previous Specter deploy) — Compose will recreate it."
    return 0
  fi
  if [[ "$DRY_RUN" -eq 1 || "$SUBCOMMAND" == "check" ]]; then
    warn "Port $port is already in use by another process. Use --port to pick a free one."
    return 0
  fi
  die "Port $port is already in use by another process. Fix: set DASHBOARD_HOST_PORT=<free-port> in $ENV_FILE (or pass --port <free-port>), then re-run. If you reach the dashboard through a tunnel/proxy, point it at the new port too."
}

# --------------------------------------------------------------------------
# Compose operations
# --------------------------------------------------------------------------
run_compose() {
  # run_compose <args...> — with the right env file, project and profile.
  if [[ "$MUSIC_ENABLED" == "true" ]]; then
    ( cd "$SCRIPT_DIR" && COMPOSE_PROFILES="music" "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" --profile music "$@" )
  else
    ( cd "$SCRIPT_DIR" && COMPOSE_PROFILES="" "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" "$@" )
  fi
}

dump_logs() {
  local tail_n="${1:-150}"
  err "----- docker compose ps -----"
  ( cd "$SCRIPT_DIR" && "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" ps ) 2>&1 >&2 || true
  err "----- specter logs (last $tail_n) -----"
  run_compose logs --no-color --tail "$tail_n" specter 2>&1 >&2 || true
  err "----- postgres logs (last 50) -----"
  run_compose logs --no-color --tail 50 postgres 2>&1 >&2 || true
  if [[ "$MUSIC_ENABLED" == "true" ]]; then
    err "----- lavalink logs (last 50) -----"
    run_compose logs --no-color --tail 50 lavalink 2>&1 >&2 || true
  fi
}

wait_for_health() {
  local port="$1"
  local url="http://127.0.0.1:${port}/health"
  local deadline=$(( SECONDS + HEALTH_TIMEOUT ))
  local last_log=0
  log "Waiting up to ${HEALTH_TIMEOUT}s for $url …"
  while (( SECONDS < deadline )); do
    if http_ok "$url"; then ok "Specter dashboard is healthy at $url"; return 0; fi
    # Fail fast if the specter container already exited — or is crash-looping
    # under restart:unless-stopped (state stays "running" between restarts,
    # so watch the restart count too). A container that is merely slow to
    # boot has a restart count of 0 and is unaffected.
    local cid state restarts
    cid="$(cd "$SCRIPT_DIR" && "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" ps -q specter 2>/dev/null || true)"
    if [[ -n "$cid" ]]; then
      state="$(docker inspect -f '{{.State.Status}}' "$cid" 2>/dev/null || echo unknown)"
      restarts="$(docker inspect -f '{{.RestartCount}}' "$cid" 2>/dev/null || echo 0)"
      if [[ "$state" == "exited" || "$state" == "dead" ]]; then
        err "specter container exited early (state=$state) before becoming healthy."
        return 1
      fi
      case "$restarts" in ''|*[!0-9]*) restarts=0 ;; esac
      if (( restarts >= 5 )); then
        err "specter container is crash-looping (restart count=$restarts) before becoming healthy."
        return 1
      fi
    fi
    if (( SECONDS - last_log >= 15 )); then
      log "...still waiting (${url})"
      last_log=$SECONDS
    fi
    sleep 3
  done
  err "Timed out after ${HEALTH_TIMEOUT}s waiting for $url"
  return 1
}

host_ip_hint() {
  if [[ "$(os_name)" == "Darwin" ]]; then
    ipconfig getifaddr en0 2>/dev/null || ipconfig getifaddr en1 2>/dev/null || echo "localhost"
  elif command -v hostname >/dev/null 2>&1; then
    hostname -I 2>/dev/null | awk '{print $1}'
  else
    echo "localhost"
  fi
}

# --------------------------------------------------------------------------
# Preflight (shared)
# --------------------------------------------------------------------------
preflight() {
  # args: strict=1 (die on problems) | strict=0 (warn only, for check/dry-run)
  local strict="${1:-1}"
  local problems=0
  log "OS: $(os_name) $(uname -m 2>/dev/null || true) | RAM: ${TOTAL_RAM_MB} MB | Disk free: $(disk_free_mb "$SCRIPT_DIR" 2>/dev/null || echo '?') MB"

  for f in docker-compose.yml Dockerfile .env.example; do
    if [[ ! -f "$SCRIPT_DIR/$f" ]]; then warn "missing file in repo: $f"; problems=$((problems+1)); fi
  done

  local free_mb; free_mb="$(disk_free_mb "$SCRIPT_DIR" 2>/dev/null || echo 0)"
  case "$free_mb" in ''|*[!0-9]*) free_mb=0 ;; esac
  if (( free_mb > 0 && free_mb < 1024 )); then
    warn "Less than 1 GB disk free — the Docker build may fail. Free space or prune: docker system prune"
    problems=$((problems+1))
  fi

  # Docker absence is NOT a preflight failure: ensure_docker installs/starts
  # it next on Linux. Only missing repo files / disk space are fatal here.
  if docker_cli_present && docker_present; then
    ok "Docker daemon responding"
  elif docker_cli_present; then
    warn "Docker CLI present but daemon NOT responding (deploy will try to start it)"
  else
    warn "Docker not installed (deploy will install it on Linux)"
  fi

  if (( strict && problems > 0 )); then
    err "$problems preflight problem(s) found (see above)"
    return 1
  fi
  return 0
}

# --------------------------------------------------------------------------
# Management subcommands
# --------------------------------------------------------------------------
setup_for_manage() {
  detect_ram_mb
  [[ -f "$ENV_FILE" ]] || die "No .env found at $ENV_FILE — nothing is deployed yet. Run ./deploy.sh first."
  if [[ -f "$ENV_FILE" ]]; then
    local m; m="$(env_get "$ENV_FILE" MUSIC_ENABLED | tr '[:upper:]' '[:lower:]')"
    MUSIC_ENABLED="$m"
    [[ "$MUSIC_ENABLED" == "true" ]] || MUSIC_ENABLED="false"
  else
    MUSIC_ENABLED="false"
    [[ -n "$FLAG_MUSIC" ]] && MUSIC_ENABLED="$FLAG_MUSIC"
  fi
  if ! detect_compose; then die "Docker Compose not found. Run ./deploy.sh first (or install Docker)."; fi
}

cmd_status() {
  setup_for_manage
  ( cd "$SCRIPT_DIR" && "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" ps || true )
}
cmd_logs() {
  setup_for_manage
  ( cd "$SCRIPT_DIR" && "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" logs -f --tail 200 specter )
}
cmd_down() {
  setup_for_manage
  log "Stopping Specter stack (project=$PROJECT_NAME, volumes kept)…"
  run_compose down --remove-orphans
  ok "Stack stopped. Data volume 'pgdata' was kept — restart with ./deploy.sh"
}

cmd_check() {
  log "Specter preflight check (read-only) — v$VERSION"
  if ! detect_compose; then warn "Docker Compose v2 not available"; fi
  preflight 0 || true
  if [[ -f "$ENV_FILE" ]]; then
    ok ".env present: $ENV_FILE"
    # Surface obvious gaps without printing secrets.
    local k v
    for k in DISCORD_TOKEN DISCORD_CLIENT_ID DISCORD_CLIENT_SECRET DISCORD_REDIRECT_URI DASHBOARD_SESSION_SECRET; do
      v="$(env_get "$ENV_FILE" "$k")"
      if [[ -z "$v" ]]; then warn "$k is empty in .env (deploy will prompt/generate where possible)"; else ok "$k is set"; fi
    done
    local ss; ss="$(env_get "$ENV_FILE" DASHBOARD_SESSION_SECRET)"
    if [[ -n "$ss" && ${#ss} -lt 32 ]]; then warn "DASHBOARD_SESSION_SECRET is shorter than 32 chars"; fi
    local mm; mm="$(env_get "$ENV_FILE" MUSIC_ENABLED)"
    log "Configured MUSIC_ENABLED=${mm:-<unset>} (RAM=${TOTAL_RAM_MB} MB)"
  else
    warn "No .env yet — deploy will create one from .env.example with generated secrets"
  fi
  local port="${HOST_PORT_FLAG:-$(env_get "$ENV_FILE" DASHBOARD_HOST_PORT 2>/dev/null || true)}"
  [[ -n "$port" ]] || port=8080
  check_port_free "$port" || true
  log "Check complete."
}

# --------------------------------------------------------------------------
# Main deploy flow
# --------------------------------------------------------------------------
acquire_lock() {
  LOCK_DIR="$SCRIPT_DIR/.deploy.lock"
  if ! mkdir "$LOCK_DIR" 2>/dev/null; then
    die "Another deploy appears to be running (lock: $LOCK_DIR). If it is stale, remove it: rm -rf $LOCK_DIR"
  fi
}

cmd_deploy() {
  acquire_lock
  TMPDIR_WORK="$(mktemp -d "${TMPDIR:-/tmp}/specter-deploy.XXXXXX")"

  detect_ram_mb
  log "Specter deploy v$VERSION — RAM=${TOTAL_RAM_MB} MB, OS=$(os_name)"

  if [[ "$DRY_RUN" -eq 1 ]]; then
    resolve_music_mode
    local port="${HOST_PORT_FLAG:-8080}"
    log "[dry-run] MUSIC_ENABLED=$MUSIC_ENABLED (profile: $([[ "$MUSIC_ENABLED" == "true" ]] && echo music || echo none))"
    log "[dry-run] would ensure Docker + Compose, create/refresh $ENV_FILE, ensure swap (Linux ≤2GB), then run:"
    log "[dry-run]   (cd $SCRIPT_DIR && ${COMPOSE_CMD[*]:-docker compose} -p $PROJECT_NAME --env-file $ENV_FILE $([[ "$MUSIC_ENABLED" == "true" ]] && echo --profile\ music) up -d --build --remove-orphans)"
    log "[dry-run]   then wait up to ${HEALTH_TIMEOUT}s for http://127.0.0.1:${port}/health"
    preflight 0 || true
    log "[dry-run] done — nothing was changed."
    return 0
  fi

  ensure_tools
  preflight 1 || die "Preflight failed; fix the problems above and re-run."
  ensure_docker
  ensure_swap

  # .env: create from example on fresh installs; back up + keep secrets otherwise.
  local env_pre_existed=0
  [[ -f "$ENV_FILE" ]] && env_pre_existed=1
  prepare_env_file
  ENV_EXISTED=$env_pre_existed
  resolve_music_mode
  fill_secrets_and_identity
  validate_env

  local port; port="$(env_get "$ENV_FILE" DASHBOARD_HOST_PORT)"; [[ -n "$port" ]] || port=8080
  check_port_free "$port"

  # Validate the rendered compose file before touching anything.
  log "Validating compose configuration…"
  ( cd "$SCRIPT_DIR" && COMPOSE_PROFILES="$([[ "$MUSIC_ENABLED" == "true" ]] && echo music)" "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" config -q ) \
    || { dump_logs 50 || true; die "docker compose config validation failed (see above)."; }
  ok "Compose configuration is valid (music=$MUSIC_ENABLED)"

  # Pull base images first (with retries — flaky networks / registries happen).
  log "Pulling base images…"
  local pull_args=(pull postgres)
  [[ "$MUSIC_ENABLED" == "true" ]] && pull_args+=(lavalink)
  if ! retry 3 run_compose "${pull_args[@]}"; then
    warn "Image pull failed after retries; continuing — 'up' will retry the pull."
  fi

  log "Building and starting the stack (first boot can take a few minutes on 1 GB)…"
  local up_args=(up -d --build --remove-orphans)
  [[ "$BUILD_NO_CACHE" -eq 1 ]] && up_args+=(--no-cache)
  if ! retry 2 run_compose "${up_args[@]}"; then
    dump_logs 150
    die "docker compose up failed. Logs above. Common causes: port already bound, out of disk, or an invalid token in .env (check specter logs)."
  fi

  if ! wait_for_health "$port"; then
    dump_logs 200
    die "Specter did not become healthy. The stack was left running for inspection. Fix the cause (usually DISCORD_TOKEN / redirect URI), then re-run ./deploy.sh"
  fi

  # Post-checks (non-fatal warnings only — the bot itself is healthy).
  local pgstate=""
  local pgid; pgid="$(cd "$SCRIPT_DIR" && "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" ps -q postgres 2>/dev/null || true)"
  if [[ -n "$pgid" ]]; then
    pgstate="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$pgid" 2>/dev/null || echo unknown)"
    [[ "$pgstate" == "healthy" ]] && ok "Postgres is healthy" || warn "Postgres state is '$pgstate' (expected healthy)"
  fi
  if [[ "$MUSIC_ENABLED" == "true" ]]; then
    local llid; llid="$(cd "$SCRIPT_DIR" && "${COMPOSE_CMD[@]}" -p "$PROJECT_NAME" --env-file "$ENV_FILE" --profile music ps -q lavalink 2>/dev/null || true)"
    if [[ -n "$llid" ]]; then
      local llstate; llstate="$(docker inspect -f '{{.State.Status}}' "$llid" 2>/dev/null || echo unknown)"
      [[ "$llstate" == "running" ]] && ok "Lavalink is running" || warn "Lavalink state is '$llstate' — music will connect once it finishes booting (first boot downloads plugins)."
    else
      warn "Lavalink container not found; music may stay unavailable. Check: docker compose logs lavalink"
    fi
  fi

  local ip; ip="$(host_ip_hint)"; [[ -n "$ip" ]] || ip="localhost"
  local redirect; redirect="$(env_get "$ENV_FILE" DISCORD_REDIRECT_URI)"
  printf '\n'
  log "${C_GREEN}${C_BOLD}Specter is up.${C_RESET}"
  log "  Dashboard : http://${ip}:${port}/"
  log "  Redirect  : ${redirect}"
  log "            (must exactly match a redirect URI in the Discord Developer Portal)"
  log "  Music     : $MUSIC_ENABLED  (RAM ${TOTAL_RAM_MB} MB)"
  log "  Logs      : cd $SCRIPT_DIR && docker compose logs -f specter   (or ./deploy.sh logs)"
  log "  Status    : ./deploy.sh status"
  log "  Update    : git pull && ./deploy.sh"
  log "  Stop      : ./deploy.sh down"
}

# --------------------------------------------------------------------------
# Entry
# --------------------------------------------------------------------------
main() {
  bootstrap_if_needed
  setup_sudo
  resolve_paths
  case "$SUBCOMMAND" in
    deploy) cmd_deploy ;;
    check) detect_ram_mb; cmd_check ;;
    status) cmd_status ;;
    logs) cmd_logs ;;
    down) cmd_down ;;
    *) die "unknown subcommand $SUBCOMMAND" ;;
  esac
}

main "$@"
