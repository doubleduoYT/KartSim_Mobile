#!/bin/sh
set -eu

if [ "$#" -ne 1 ] || [ ! -f "$1/client/vite.config.ts" ]; then
    printf 'Usage: %s /path/to/local/KartSim-upstream\n' "$0" >&2
    exit 2
fi

cd "$1/client"
# The Android app chooses the loopback port at runtime. Override any developer
# .env values that would send account or resource API calls to another origin.
export VITE_MULTIPLAYER_BACKEND_ORIGIN=''
export VITE_MULTIPLAYER_SAME_ORIGIN=1
export VITE_MULTIPLAYER_TRANSPORT=websocket
npm run build
