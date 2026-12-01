#!/usr/bin/env bash
# Writes the catalog of providers and models that Gotato Desktop embeds,
# models/catalog/snapshot.json.gz (gzipped), from the open catalog at
# https://models.dev/api.json, or from a copy of it given as the argument.
# Prints how many providers and models it kept, and its size.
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
