#!/usr/bin/env bash
# Publish the page: put the folder site/ of HEAD on the branch site, from which
# jinhuang712/projects builds https://project.huangjin.online/gotato/ every six
# hours. The branch holds the page alone and only moves forward.
#
# Usage: scripts/site-publish.sh             publish, when the page has changed
#        scripts/site-publish.sh --replace   publish over a change made by hand
set -euo pipefail
cd "$(dirname "$0")/.."

readonly mark="Published from"
page=$(git rev-parse HEAD:site)
git fetch --quiet origin site
live=$(git rev-parse FETCH_HEAD)

if [ "$page" = "$(git rev-parse "$live^{tree}")" ]; then
  echo "the page is up to date"
  exit 0
fi
# [DATA-LOSS] a change made on the branch by hand is not in site/, and publishing would drop it.
if [ "${1:-}" != --replace ] && [[ $(git log -1 --format=%b "$live") != "$mark "* ]]; then
  echo "the branch site was changed by hand in $live: bring the change to site/, then use --replace" >&2
  exit 1
fi
next=$(git commit-tree "$page" -p "$live" -m "docs(site): publish the page" -m "$mark $(git rev-parse HEAD)")
git push --quiet origin "$next:refs/heads/site"
echo "published $next"
