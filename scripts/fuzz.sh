#!/usr/bin/env bash
set -euo pipefail

fuzztime="${1:-10s}"
targets=(
  "internal/mail:FuzzSanitizeText"
  "internal/mail:FuzzHTMLToText"
  "internal/mail:FuzzParseSearchQuery"
  "internal/mbox:FuzzParse"
  "internal/spam:FuzzEvaluate"
  "internal/resend:FuzzVerifyWebhook"
  "internal/store:FuzzNormalizeChatChannelName"
)

for entry in "${targets[@]}"; do
  pkg="${entry%%:*}"
  target="${entry##*:}"
  echo "== fuzzing ${pkg} ${target} for ${fuzztime}"
  go test "./${pkg}" -run '^$' -fuzz "^${target}$" -fuzztime "${fuzztime}" -timeout 120s
done
