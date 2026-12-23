#!/usr/bin/env bash
set -euo pipefail

project_dir=${1:?Please specify the project directory}
commit_sha=${2:?Please specify the SHA of the verified commit}

cd -- "$project_dir"

if ! git diff --quiet || ! git diff --cached --quiet; then
  echo 'There are uncommitted changes' >&2
  exit 1
fi

git fetch --no-tags origin main

if [[ $(git rev-parse FETCH_HEAD) != "$commit_sha" ]]; then
  echo 'Skipping outdated deploy: main has been updated'
  exit 0 # зеленый в GitHub Actions, но деплой не будет выполнен
fi

git checkout --detach "$commit_sha"

make config
make up
