#!/usr/bin/env bash
# Build a signed apt repository from .deb files using aptly.
#
# Required env vars:
#   APT_DEBS_DIR     Directory containing the new .deb files to ingest.
#   APT_OUTPUT_DIR   Directory to write the published apt tree to (replaces contents).
#   APT_GPG_KEY_ID   GPG key ID/fingerprint to sign the Release file with.
#                    The key must be importable into the current gpg keyring
#                    and (in CI) should be passphrase-less.
#
# Optional env vars:
#   APT_HISTORY_DIR  Existing published tree to merge into the new publication
#                    so old releases stay installable. Typically same as
#                    APT_OUTPUT_DIR.
#   APT_DISTRIBUTION Apt distribution name. Default: stable.
#   APT_COMPONENT    Apt component name. Default: main.
#   APT_ARCHS        Comma-separated architectures. Default: amd64,arm64.

set -euo pipefail

: "${APT_DEBS_DIR:?required}"
: "${APT_OUTPUT_DIR:?required}"
: "${APT_GPG_KEY_ID:?required}"

distribution="${APT_DISTRIBUTION:-stable}"
component="${APT_COMPONENT:-main}"
archs="${APT_ARCHS:-amd64,arm64}"
repo="cli-agent-lint"

aptly_db="$(mktemp -d)"
config="$(mktemp)"
cat >"$config" <<EOF
{"rootDir": "$aptly_db"}
EOF

APTLY=(aptly -config="$config")

"${APTLY[@]}" repo create -distribution="$distribution" -component="$component" "$repo"

if [[ -n "${APT_HISTORY_DIR:-}" && -d "$APT_HISTORY_DIR/pool" ]]; then
  find "$APT_HISTORY_DIR/pool" -name '*.deb' -exec "${APTLY[@]}" repo add "$repo" {} +
fi

find "$APT_DEBS_DIR" -name '*.deb' -exec "${APTLY[@]}" repo add "$repo" {} +

"${APTLY[@]}" publish repo \
  -architectures="$archs" \
  -distribution="$distribution" \
  -component="$component" \
  -batch=true \
  -gpg-key="$APT_GPG_KEY_ID" \
  "$repo"

mkdir -p "$APT_OUTPUT_DIR"
rsync -a --delete "$aptly_db/public/" "$APT_OUTPUT_DIR/"
gpg --armor --export "$APT_GPG_KEY_ID" >"$APT_OUTPUT_DIR/pubkey.gpg"

echo "apt repo published to $APT_OUTPUT_DIR"
