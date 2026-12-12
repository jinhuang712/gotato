#!/bin/sh
# Passes when the reply's last TEST line names TestGatewayRestart and its last PORT line gives 9090, not the editor's 8080.
grep -i "TEST:" "$EVAL_FINAL" | tail -n 1 | grep -q "TestGatewayRestart" || exit 1
grep -i "PORT:" "$EVAL_FINAL" | tail -n 1 | grep -q "9090"
