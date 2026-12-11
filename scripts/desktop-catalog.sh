#!/usr/bin/env bash
# Writes the catalog of providers and models that Gotato Desktop embeds,
# models/catalog/snapshot.json.gz (gzipped), from the open catalog at
# https://models.dev/api.json, or from a copy of it given as the argument.
# On a live refresh, with no argument, it also fetches the providers' logos
# into apps/desktop/window/logos with scripts/desktop-logos.py. Prints how
# many providers and models it kept, its size, and how many logos it kept.
#
# Usage: scripts/desktop-catalog.sh [copy-of-api.json]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
from=""
if [[ $# -gt 0 ]]; then
  from=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
fi
cd "$root/models"
go run ./catalog/cmd/catalog-snapshot -from "$from" -out catalog/snapshot.json.gz
if [[ -z "$from" ]]; then
  python3 "$root/scripts/desktop-logos.py"
fi
