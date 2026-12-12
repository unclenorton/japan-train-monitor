#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
{
  cat "$(go env GOROOT)/LICENSE"
  GOOS=linux GOARCH=arm CGO_ENABLED=0 go list -deps -f '{{if .Module}}{{.Module.Dir}}{{end}}' . |
    sort -u | while IFS= read -r dir; do
      [ -n "$dir" ] && [ "$dir" != "$PWD" ] || continue
      for license in "$dir"/LICENSE*; do
        [ -f "$license" ] || continue
        printf '\n\n%s / %s\n\n' "$(basename "$dir")" "$(basename "$license")"
        cat "$license"
      done
    done
} > bin/DEPENDENCIES.txt
COPYFILE_DISABLE=1 tar -czf bin/train-monitor-pi.tar.gz \
  bin/train-monitor-arm bin/train-monitor-arm64 bin/DEPENDENCIES.txt \
  deploy/install.sh deploy/*.service README.md CONTRIBUTING.md LICENSE \
  assets/OFL.txt docs/*.md docs/spring.png docs/summer.png docs/autumn.png \
  docs/winter.png docs/last-train.png
