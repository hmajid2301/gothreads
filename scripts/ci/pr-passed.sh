#!/usr/bin/env bash
# Exits 0 only when this push's commit already passed the job in its pull request; any doubt exits 1 so the job runs.
set -u

job=$1
[ "${GITHUB_EVENT_NAME:-}" = push ] || exit 1
[ -n "${GITHUB_SERVER_URL:-}" ] && [ -n "${GITHUB_REPOSITORY:-}" ] && [ -n "${GITHUB_SHA:-}" ] || exit 1

url=$(printf '%s/api/v1/repos/%s/commits/%s/status' "$GITHUB_SERVER_URL" "$GITHUB_REPOSITORY" "$GITHUB_SHA")
context=$(printf 'CI / %s (pull_request)' "$job")
state=$(curl -fsS --max-time 10 "$url" | jq -r --arg c "$context" '[(.statuses // [])[] | select(.context == $c) | .status] | first // empty') || exit 1

if [ "$state" = success ]; then
	printf '%s already passed for %s in its pull request, skipping\n' "$job" "$GITHUB_SHA"
	exit 0
fi
exit 1
