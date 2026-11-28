#!/usr/bin/env bash
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/release-notes.sh"
repo="$(mktemp -d)"
trap 'rm -rf -- "$repo"' EXIT

git -C "$repo" init -q
git -C "$repo" config user.name "Developer"
git -C "$repo" config user.email "dev@example.com"

commit_as() {
    local name=$1 email=$2 msg=$3
    GIT_AUTHOR_NAME="$name" GIT_AUTHOR_EMAIL="$email" \
        GIT_COMMITTER_NAME="$name" GIT_COMMITTER_EMAIL="$email" \
        git -C "$repo" commit --allow-empty -q -m "$msg"
}

commit_as "Developer" "dev@example.com" "chore: initial release"
git -C "$repo" tag v1.0.0

# Create a side-branch hotfix tag v1.0.1 and merge it later so topological distance
# would pick v1.0.1 over v2.0.0-rc.1 if git describe were used.
git -C "$repo" checkout -q -b hotfix
commit_as "Developer" "dev@example.com" "fix: hotfix on main"
git -C "$repo" tag v1.0.1

git -C "$repo" checkout -q -b dev v1.0.0
commit_as "Developer" "dev@example.com" "feat: prepare rc1"
git -C "$repo" tag v2.0.0-rc.1
commit_as "github-actions[bot]" "41898282+github-actions[bot]@users.noreply.github.com" "Update mihosh to v2.0.0-rc.1"
commit_as "dependabot[bot]" "49699333+dependabot[bot]@users.noreply.github.com" "chore(deps): bump example from 1 to 2"

# Merge hotfix closer to HEAD than v2.0.0-rc.1.
git -C "$repo" merge --no-ff -q -m "Merge branch 'hotfix' into dev" hotfix

commit_as "Developer" "dev@example.com" "feat(tui): add 5-tier latency colors"
commit_as "Developer" "dev@example.com" "Feat!: capitalize breaking feature"
commit_as "Developer" "dev@example.com" "perf: reduce allocations"
commit_as "Developer" "dev@example.com" "Fix: handle uppercase fix"
commit_as "Developer" "dev@example.com" "bug: resolve edge case"
commit_as "Developer" "dev@example.com" "revert: revert previous change"
commit_as "Developer" "dev@example.com" 'Revert "feat: experimental toggle"'
commit_as "Developer" "dev@example.com" "docs: update guide"
commit_as "Developer" "dev@example.com" "refactor: tidy helper"
commit_as "Developer" "dev@example.com" "ci: update workflow"
# Add an existing tag on HEAD to verify co-located tags do not produce an empty range.
git -C "$repo" tag v2.0.0-rc.2-alt
head_sha=$(git -C "$repo" rev-parse HEAD)

rc_notes=$(git -C "$repo" -c safe.directory="$repo" status >/dev/null && (cd "$repo" && bash "$script" v2.0.0-rc.2 "$head_sha" https://example.com/org/mihosh))

grep -qF '**Full Changelog**: [v2.0.0-rc.1...v2.0.0-rc.2](https://example.com/org/mihosh/compare/v2.0.0-rc.1...v2.0.0-rc.2)' <<<"$rc_notes"
if grep -q 'Update mihosh to\|bump example\|prepare rc1' <<<"$rc_notes"; then
    echo "RC notes leaked bot or pre-v2.0.0-rc.1 commits:" >&2
    echo "$rc_notes" >&2
    exit 1
fi

stable_notes=$(cd "$repo" && bash "$script" v2.0.0 "$head_sha" https://example.com/org/mihosh)

grep -qF '**Full Changelog**: [v1.0.1...v2.0.0](https://example.com/org/mihosh/compare/v1.0.1...v2.0.0)' <<<"$stable_notes"
grep -q 'feat: prepare rc1' <<<"$stable_notes"
if grep -q 'Update mihosh to\|bump example' <<<"$stable_notes"; then
    echo "Stable notes leaked bot commits:" >&2
    echo "$stable_notes" >&2
    exit 1
fi

python3 - "$rc_notes" <<'PY'
import sys

text = sys.argv[1]
sections = {}
cur = None
for line in text.splitlines():
    if line.startswith("## "):
        cur = line[3:].strip()
        sections[cur] = []
    elif cur and line.startswith("- "):
        sections[cur].append(line)

want_feat = [
    "feat(tui): add 5-tier latency colors",
    "Feat!: capitalize breaking feature",
    "perf: reduce allocations",
]
want_fix = [
    "Fix: handle uppercase fix",
    "bug: resolve edge case",
    "revert: revert previous change",
    'Revert "feat: experimental toggle"',
    "fix: hotfix on main",
]
want_maint = [
    "docs: update guide",
    "refactor: tidy helper",
    "ci: update workflow",
]

for item in want_feat:
    assert any(item in l for l in sections.get("What's Changed", [])), f"missing in What's Changed: {item}"
for item in want_fix:
    assert any(item in l for l in sections.get("BUG & Fix", [])), f"missing in BUG & Fix: {item}"
for item in want_maint:
    assert any(item in l for l in sections.get("Maintenance", [])), f"missing in Maintenance: {item}"

assert len(sections.get("What's Changed", [])) == len(want_feat), sections.get("What's Changed")
assert len(sections.get("BUG & Fix", [])) == len(want_fix), sections.get("BUG & Fix")
assert len(sections.get("Maintenance", [])) == len(want_maint), sections.get("Maintenance")
PY

echo "Release notes categorization and tag comparison tests passed."
