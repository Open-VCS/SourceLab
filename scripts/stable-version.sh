#!/usr/bin/env bash
# Validate the release version stored on the Stable branch.
set -euo pipefail

version_path=config/stable.version

valid_version() {
  [[ $1 =~ ^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$ ]]
}

version_advances() {
  [[ $1 != "$2" && $(printf '%s\n' "$1" "$2" | LC_ALL=C sort -V | tail -n 1) == "$2" ]]
}

read_version() {
  local ref=$1 version
  if ! version=$(git show "$ref:$version_path" 2>/dev/null) || ! valid_version "$version" || [[ $version == 0.0.0 ]]; then
    printf '%s must contain one nonzero MAJOR.MINOR.PATCH version at %s.\n' "$ref" "$version_path" >&2
    return 1
  fi
  printf '%s\n' "$version"
}

validate_advance() {
  local base=$1 requested=$2 current
  if ! valid_version "$requested" || [[ $requested == 0.0.0 ]]; then
    printf 'Expected a nonzero MAJOR.MINOR.PATCH version.\n' >&2
    return 1
  fi
  git cat-file -e "$base^{commit}"
  if ! git cat-file -e "$base:$version_path" 2>/dev/null; then
    return 0 # first numbered Stable release
  fi
  current=$(read_version "$base")
  if ! version_advances "$current" "$requested"; then
    printf 'Stable version must advance past %s (requested %s).\n' "$current" "$requested" >&2
    return 1
  fi
}

# Compare independent shallow checkouts without fetching or retaining remote
# credentials. The prior checkout must be the event's exact commit.
validate_checkout_advance() {
  local checkout=$1 base=$2 requested
  if [[ ! $base =~ ^[0-9a-f]{40}$ || $base == 0000000000000000000000000000000000000000 ]] ||
     [[ $(git -C "$checkout" rev-parse HEAD) != "$base" ]]; then
    printf 'The prior Stable checkout does not match the exact event revision.\n' >&2
    return 1
  fi
  requested=$(read_version HEAD) || return 1
  ( cd -- "$checkout" && validate_advance "$base" "$requested" )
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
  case ${1:-} in
    read) read_version "${2:?commit required}" ;;
    check) validate_advance "${2:?base commit required}" "${3:?version required}" ;;
    check-checkout) validate_checkout_advance "${2:?prior checkout required}" "${3:?base commit required}" ;;
    *)
      printf 'Usage: stable-version.sh read <commit> | check <base-commit> <version> | check-checkout <prior-checkout> <base-commit>\n' >&2
      exit 2
      ;;
  esac
fi
