#!/bin/sh
# Package the Helm plugin into stageproof-<version>.tgz.
# When STAGEPROOF_PLUGIN_KEYRING and STAGEPROOF_PLUGIN_PASSPHRASE_FILE are set,
# also write stageproof-<version>.tgz.prov. Helm 4 verifies that file.
set -eu

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
helm=${HELM:-helm}
dest=${1:-"$root/dist"}
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

cp "$root/plugin.yaml" "$stage/plugin.yaml"
mkdir -p "$stage/plugin"
cp "$root/plugin/install.sh" "$stage/plugin/install.sh"
chmod 755 "$stage/plugin/install.sh"
mkdir -p "$dest"

if [ -n "${STAGEPROOF_PLUGIN_KEYRING:-}" ]; then
  if [ -z "${STAGEPROOF_PLUGIN_PASSPHRASE_FILE:-}" ]; then
    echo "stageproof: STAGEPROOF_PLUGIN_PASSPHRASE_FILE is empty" >&2
    exit 2
  fi
  "$helm" plugin package "$stage" --destination "$dest" \
    --keyring "$STAGEPROOF_PLUGIN_KEYRING" \
    --key "${STAGEPROOF_PLUGIN_KEY_NAME:-Stageproof Plugin}" \
    --passphrase-file "$STAGEPROOF_PLUGIN_PASSPHRASE_FILE"
else
  "$helm" plugin package "$stage" --destination "$dest" --sign=false
fi
