#!/usr/bin/env bash
set -euo pipefail

version=${1:?release tag required}
commit=${2:?release commit required}
repository_url=${3:?repository URL required}
version_pattern='^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'

commit_sha=$(git rev-parse "$commit^{commit}")

# Compare stable releases to the previous stable tag so RC changes are included,
# and sort by semantic version so merged side-branch tags do not shadow recent tags.
tags=$(git -c versionsort.suffix=- tag --merged "$commit" --sort=-v:refname)
previous=
range=$commit
while IFS= read -r tag; do
    if [[ -z "$tag" || "$tag" == "$version" || ! "$tag" =~ $version_pattern ]]; then
        continue
    fi
    if [[ "${version%%+*}" != *-* && "${tag%%+*}" == *-* ]]; then
        continue
    fi
    if [[ "$(git rev-parse "$tag^{commit}")" == "$commit_sha" ]]; then
        continue
    fi
    previous=$tag
    range="$previous..$commit"
    break
done <<< "$tags"

feat_re='^(feat|feature|perf)(\([^)]*\))?!?:'
fix_re='^(fix|bug|revert)(\([^)]*\))?!?:'
revert_re='^revert[[:space:]]'
shopt -s nocasematch
changes=$(git log --no-merges --format='%H%x09%an%x09%ae%x09%s' "$range")
features= fixes= maintenance=
while IFS=$'\t' read -r hash author email subject; do
    if [[ -z "$hash" ]]; then
        continue
    fi
    if [[ "$author" == *"[bot]"* || "$author" == "bot" || "$author" == "github-actions" || "$email" == *"[bot]"* ]]; then
        continue
    fi
    entry="- [\`${hash:0:7}\`]($repository_url/commit/$hash) $subject"$'\n'
    if [[ "$subject" =~ $feat_re ]]; then
        features+=$entry
    elif [[ "$subject" =~ $fix_re || "$subject" =~ $revert_re ]]; then
        fixes+=$entry
    else
        maintenance+=$entry
    fi
done <<< "$changes"

if [[ -n "$features" ]]; then
    printf "## What's Changed\n\n%s\n" "$features"
fi
if [[ -n "$fixes" ]]; then
    printf '## BUG & Fix\n\n%s\n' "$fixes"
fi
if [[ -n "$maintenance" ]]; then
    printf '## Maintenance\n\n%s\n' "$maintenance"
fi
if [[ -n "$previous" ]]; then
    printf '**Full Changelog**: [%s...%s](%s/compare/%s...%s)\n' "$previous" "$version" "$repository_url" "$previous" "$version"
fi
