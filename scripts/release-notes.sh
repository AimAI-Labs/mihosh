#!/usr/bin/env bash
set -euo pipefail

version=${1:?release tag required}
commit=${2:?release commit required}
repository_url=${3:?repository URL required}
version_pattern='^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'

# Compare stable releases to the previous stable tag so RC changes are included.
tags=$(git tag --merged "$commit")
matches=()
while IFS= read -r tag; do
    if [[ "$tag" == "$version" || ! "$tag" =~ $version_pattern ]]; then
        continue
    fi
    if [[ "${version%%+*}" != *-* && "${tag%%+*}" == *-* ]]; then
        continue
    fi
    matches+=("--match=$tag")
done <<< "$tags"

previous=
range=$commit
if (( ${#matches[@]} )); then
    previous=$(git describe --tags --abbrev=0 "${matches[@]}" "$commit")
    range="$previous..$commit"
fi

changes=$(git log --no-merges --format='%H%x09%s' "$range")
features= fixes= maintenance=
while IFS=$'\t' read -r hash subject; do
    if [[ -z "$hash" ]]; then
        continue
    fi
    entry="- [\`${hash:0:7}\`]($repository_url/commit/$hash) $subject"$'\n'
    type=${subject%%[:(!]*}
    case "$type" in
        feat|feature|perf) features+=$entry ;;
        fix|bug|revert) fixes+=$entry ;;
        *) maintenance+=$entry ;;
    esac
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
