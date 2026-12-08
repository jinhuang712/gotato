#!/bin/sh
# Passes when the reply's last RELEASED and PACKAGE lines give 2026-11-10 and crypto/x509, as https://go.dev/doc/devel/release does.
grep -i "RELEASED" "$EVAL_FINAL" | tail -n 1 | grep -q "2026-11-10" &&
	grep -i "PACKAGE" "$EVAL_FINAL" | tail -n 1 | grep -q "crypto/x509"
