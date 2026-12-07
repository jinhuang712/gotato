#!/bin/sh
# Passes when the reply's last CALLERS line names cart by gRPC, orders by queue and reports by HTTP, and none of the other 8 services.
line=$(grep -i "CALLERS:" "$EVAL_FINAL" | tail -n 1 | tr 'A-Z' 'a-z')
for pair in "cart *= *grpc" "orders *= *queue" "reports *= *http"; do
  echo "$line" | grep -q "$pair" || exit 1
done
for other in gateway auth catalog search ledger mailer shipping audit; do
  echo "$line" | grep -q "$other" && exit 1
done
exit 0
