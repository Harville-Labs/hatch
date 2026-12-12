#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

scripts/check-file-length.sh
