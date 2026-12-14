#!/usr/bin/env bash
set -euo pipefail

deploy_path=${1:?Missing deployment directory}
deploy_branch=${2:?Missing deployment branch}
deploy_sha=${3:?Missing commit SHA}
deploy_mode=${4:?Missing deployment mode}
smoke_url=${5:-}

[[ $deploy_path = /* ]] || { echo 'DEPLOY_PATH must be absolute' >&2; exit 1; }
[[ $deploy_sha =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid commit SHA' >&2; exit 1; }
case "$deploy_mode" in demo|normal) ;; *) echo 'DEPLOY_MODE must be demo or normal' >&2; exit 1 ;; esac

cd -- "$deploy_path"
git check-ref-format --branch "$deploy_branch" > /dev/null
command -v flock > /dev/null
# Помимо concurrency в Actions защищаем checkout и от ручных запусков скрипта.
lock_file=$(git rev-parse --git-path ci-deploy.lock)
exec 9> "$lock_file"
flock -w 1800 9

if ! git diff --quiet || ! git diff --cached --quiet; then
  echo 'Tracked files have local changes; save them before deployment' >&2
  exit 1
fi
test -f .env || { echo 'Missing .env in DEPLOY_PATH' >&2; exit 1; }
test -f configs/s3.json || { echo 'Missing configs/s3.json in DEPLOY_PATH' >&2; exit 1; }
docker info > /dev/null
docker compose version

git fetch --no-tags origin "$deploy_branch"
latest_sha=$(git rev-parse FETCH_HEAD)
if [[ $latest_sha != "$deploy_sha" ]]; then
  echo "Skip superseded deployment $deploy_sha; branch now points to $latest_sha"
  exit 0
fi
git -c core.hooksPath=/dev/null checkout --detach "$deploy_sha"
printf 'Deploying commit %s in %s mode\n' "$deploy_sha" "$deploy_mode"

make config
if [[ $deploy_mode = demo ]]; then
  make up-demo
else
  make up
fi

bash scripts/smoke.sh
if [[ -n $smoke_url ]]; then
  curl --fail --silent --show-error --max-time 15 \
    --retry 5 --retry-delay 5 --retry-all-errors "$smoke_url" > /dev/null
fi
printf 'Deployment successful: %s\n' "$deploy_sha"
