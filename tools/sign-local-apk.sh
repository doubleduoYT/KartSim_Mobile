#!/bin/sh
set -eu

if [ "$#" -ne 3 ]; then
    printf 'Usage: %s candidate.apk hgsoft-keystore signed-output.apk\n' "$0" >&2
    exit 2
fi

candidate=$1
keystore=$2
output=$3
: "${ANDROID_HOME:?Set ANDROID_HOME to your Android SDK}"
: "${KARTSIM_KEY_ALIAS:?Set KARTSIM_KEY_ALIAS to the owner-held key alias}"
tools="$ANDROID_HOME/build-tools/35.0.0"
expected=2ff8dcd66428e7045bbf7827b7765739424fe3161f5648bdf99239f1810339ff

if [ ! -f "$candidate" ] || [ ! -f "$keystore" ] || [ -e "$output" ]; then
    printf 'Provide an existing APK and keystore, and a new output path.\n' >&2
    exit 2
fi

"$tools/aapt2" dump badging "$candidate" | grep -F "package: name='com.hgsoft.kartsim.androidport'" >/dev/null
temporary=$(mktemp -d "$(dirname "$output")/.kartsim-sign.XXXXXX")
trap 'rm -r "$temporary"' EXIT
signed="$temporary/game.apk"
"$tools/apksigner" sign --ks "$keystore" --ks-key-alias "$KARTSIM_KEY_ALIAS" --out "$signed" "$candidate"
certs=$("$tools/apksigner" verify --print-certs "$signed")
actual=$(printf '%s\n' "$certs" | sed -n 's/^Signer #1 certificate SHA-256 digest: //p')
if [ "$actual" != "$expected" ]; then
    printf 'The signer does not match the existing HGSoft bundled APK.\n' >&2
    exit 1
fi
# A hard link publishes the verified file only if the destination is still new.
ln "$signed" "$output"
sha256sum "$output"
