#!/bin/sh
# Prüft vor einem Release, dass alles zur Versionsnummer passt, und schreibt den Text für das GitHub-Release.
#
#   .github/release-check.sh 0.1.0 [notes.md]
#
# Geprüft: Versionsnummer nach SemVer, Abschnitt "## [0.1.0] – JJJJ-MM-TT" in CHANGELOG.md mit Inhalt,
# Standardversion des Images in docker-compose.yml. Lokal vor dem Taggen ausführbar.
set -eu
version="${1:?Aufruf: release-check.sh <version> [notes.md]}"
notes="${2:-/dev/stdout}"
root="$(cd "$(dirname "$0")/.." && pwd)"

if ! printf '%s\n' "$version" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'; then
  echo "Fehler: \"$version\" ist keine Versionsnummer wie 0.1.0 (Tag: v0.1.0)" >&2
  exit 1
fi

# Abschnitt der Version im Änderungsprotokoll: von "## [version]" bis zur nächsten "## "-Überschrift
heading="$(grep -E "^## \[$(printf '%s' "$version" | sed 's/\./\\./g')\] – [0-9]{4}-[0-9]{2}-[0-9]{2}$" "$root/CHANGELOG.md" || true)"
if [ -z "$heading" ]; then
  echo "Fehler: CHANGELOG.md hat keinen Abschnitt \"## [$version] – JJJJ-MM-TT\"" >&2
  exit 1
fi
body="$(awk -v h="$heading" '$0 == h {on = 1; next} on && /^## / {exit} on {print}' "$root/CHANGELOG.md")"
if [ -z "$(printf '%s' "$body" | tr -d '[:space:]')" ]; then
  echo "Fehler: Abschnitt $heading in CHANGELOG.md ist leer" >&2
  exit 1
fi

if ! grep -Fq "ghcr.io/mslabs-tech/billbird:\${BILLBIRD_VERSION:-$version}" "$root/docker-compose.yml"; then
  echo "Fehler: docker-compose.yml muss als Standard die Version $version eintragen: \${BILLBIRD_VERSION:-$version}" >&2
  exit 1
fi

{
  # Links ins Handbuch auf den Stand des Tags zeigen lassen (relative Links gehen im Release ins Leere)
  printf '%s\n' "$body" | sed -e '/./,$!d' -e "s#](docs/#](https://github.com/mslabs-tech/billbird/blob/v$version/docs/#g"
  printf '\n---\n\nDocker-Image: `ghcr.io/mslabs-tech/billbird:%s` · Aktualisieren: [Handbuch](https://github.com/mslabs-tech/billbird/blob/v%s/docs/installation.md#aktualisieren)\n' "$version" "$version"
} > "$notes"
