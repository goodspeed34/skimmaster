#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
go run ./scripts/release package
