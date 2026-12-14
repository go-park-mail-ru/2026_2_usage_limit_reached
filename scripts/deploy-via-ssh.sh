#!/usr/bin/env bash
set -euo pipefail

: "${DEPLOY_HOST:?Set DEPLOY_HOST}"
: "${DEPLOY_USER:?Set DEPLOY_USER}"
: "${DEPLOY_PATH:?Set DEPLOY_PATH}"
: "${DEPLOY_BRANCH:?Set DEPLOY_BRANCH}"
: "${DEPLOY_SHA:?Set DEPLOY_SHA}"
: "${SSH_PRIVATE_KEY:?Set SSH_PRIVATE_KEY secret}"
: "${SSH_KNOWN_HOSTS:?Set SSH_KNOWN_HOSTS secret}"
DEPLOY_PORT=${DEPLOY_PORT:-22}
DEPLOY_MODE=${DEPLOY_MODE:-demo}

[[ $DEPLOY_HOST =~ ^[a-zA-Z0-9][a-zA-Z0-9.:-]*$ ]] || { echo 'Invalid DEPLOY_HOST' >&2; exit 1; }
[[ $DEPLOY_USER =~ ^[a-zA-Z_][a-zA-Z0-9_-]*$ ]] || { echo 'Invalid DEPLOY_USER' >&2; exit 1; }
[[ $DEPLOY_PORT =~ ^[0-9]+$ ]] || { echo 'Invalid DEPLOY_PORT' >&2; exit 1; }

umask 077
ssh_dir=$(mktemp -d "${RUNNER_TEMP:-/tmp}/deploy-ssh.XXXXXX")
trap 'rm -rf -- "$ssh_dir"' EXIT
printf '%s\n' "$SSH_PRIVATE_KEY" > "$ssh_dir/key"
printf '%s\n' "$SSH_KNOWN_HOSTS" > "$ssh_dir/known_hosts"
unset SSH_PRIVATE_KEY SSH_KNOWN_HOSTS

# BatchMode не сможет запросить пароль ключа в CI.
ssh-keygen -y -P '' -f "$ssh_dir/key" > /dev/null

# %q сохраняет аргументы при передаче через удалённую bash-оболочку.
printf -v remote_command 'bash -s -- %q %q %q %q %q' \
  "$DEPLOY_PATH" "$DEPLOY_BRANCH" "$DEPLOY_SHA" "$DEPLOY_MODE" "${DEPLOY_SMOKE_URL:-}"
ssh -i "$ssh_dir/key" -p "$DEPLOY_PORT" \
  -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o "UserKnownHostsFile=$ssh_dir/known_hosts" \
  -o ConnectTimeout=15 -o ServerAliveInterval=30 -o ServerAliveCountMax=6 \
  "$DEPLOY_USER@$DEPLOY_HOST" "$remote_command" < scripts/deploy-server.sh
