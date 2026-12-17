#!/usr/bin/env bash
# Makes the engine's list of genuine TypeScript releases,
# code-qc/internal/infrastructure/tsrelease/releases.json, from the npm
# registry: every stable release from 4.0 to 6.x, each taken only when its
# registry signature, made with one of npm's keys pinned in the tool, and its
# archive's integrity hash check out. Archives are read in memory; nothing in
# them runs. A release already in the list must come out the same.
# docs/releasing.md says when to run it.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root/code-qc"
go run ./cmd/typescript-releases internal/infrastructure/tsrelease/releases.json
