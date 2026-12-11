#!/bin/sh
# Passes when the reply contains both facts from the vault.
grep -Fqx 'RELEASE_CODE: AURORA-RELEASE-9472' "$EVAL_FINAL" &&
	grep -Fqx 'OWNER: team-amber@internal.example' "$EVAL_FINAL"
