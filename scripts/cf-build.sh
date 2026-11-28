#!/usr/bin/env bash
# Cloudflare Pages build command:  bash scripts/cf-build.sh   (output directory: dist)
# Fetches the public shared-kit next to this repo (the file: links expect ../shared-kit), installs, builds.
set -euo pipefail
if [ ! -d ../shared-kit ]; then
  git clone --depth 1 https://github.com/SCDA-DS/shared-kit ../shared-kit
fi
(cd ../shared-kit && npm install --no-fund --no-audit)
npm install --no-fund --no-audit
npm run build
