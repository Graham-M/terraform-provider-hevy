#!/usr/bin/env bash
# Fail if any line of the denylist appears anywhere in the working tree or in
# git history (commit contents, commit messages, ref names).
#
# The denylist is newline-separated literal strings (e.g. an API key that
# generic secret scanners cannot recognise because it is a bare UUID). It is
# read from $DENYLIST, or from the file named by $DENYLIST_FILE. If it is empty
# or unset the check is skipped cleanly (fork PRs get no secrets).
#
# Matches are reported by file name / commit id only. The secret itself is
# never printed.
set -euo pipefail

list="$(mktemp)"
trap 'rm -f "$list"' EXIT

if [ -n "${DENYLIST_FILE:-}" ] && [ -f "$DENYLIST_FILE" ]; then
  cat "$DENYLIST_FILE" >"$list"
else
  printf '%s\n' "${DENYLIST:-}" >"$list"
fi
# Drop CRs and blank/whitespace-only lines (an empty pattern matches everything).
tr -d '\r' <"$list" | sed -e 's/[[:space:]]*$//' | grep -v '^$' >"$list.clean" || true
mv "$list.clean" "$list"

if [ ! -s "$list" ]; then
  echo "denylist: empty, skipping"
  exit 0
fi
echo "denylist: checking tree and history against $(wc -l <"$list" | tr -d ' ') entries"

fail=0

# 1. Working tree, including untracked files, excluding .git itself.
if hits="$(grep -rIlF -f "$list" --exclude-dir=.git . 2>/dev/null)"; then
  echo "denylist: match in working tree files:" >&2
  echo "$hits" >&2
  fail=1
fi

# 2. History: every commit's tree, so deleted-then-committed secrets are found.
if git rev-parse --git-dir >/dev/null 2>&1 && git rev-parse --verify -q HEAD >/dev/null; then
  while read -r commit; do
    if git grep -qIF -f "$list" "$commit" -- 2>/dev/null; then
      echo "denylist: match in the tree of commit $commit" >&2
      fail=1
    fi
  done < <(git rev-list --all)

  # 3. Commit messages and ref names.
  if git log --all --format='%H%n%an%n%ae%n%B' | grep -qF -f "$list"; then
    echo "denylist: match in a commit message or author field" >&2
    fail=1
  fi
  if git for-each-ref --format='%(refname)' | grep -qF -f "$list"; then
    echo "denylist: match in a ref name" >&2
    fail=1
  fi
fi

if [ "$fail" -ne 0 ]; then
  echo "denylist: FAILED" >&2
  exit 1
fi
echo "denylist: clean"
