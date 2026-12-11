#!/usr/bin/env bash
# Runs only as an explicit administrative command, never during startup.
set -euo pipefail

fail() { printf 'SourceLab data migration: %s\n' "$*" >&2; exit 1; }

root=/data
uid=10001
mode=
[[ $# != 0 ]] || fail 'expected --check or --apply (see --help)'
if [[ $# != 0 ]]; then
  case "$1" in
    --check) mode=check ;;
    --apply) mode=apply ;;
    -h|--help)
      printf '%s\n' 'Usage: migrate-data (--check | --apply) [--uid NON_ROOT_UID]' \
        'Stop SourceLab and back up its existing bind-mounted data first.' \
        'The default target is UID 10001. Check mode does not change files.'
      exit 0 ;;
    *) fail 'expected --check or --apply (see --help)' ;;
  esac
  shift
  if [[ $# != 0 ]]; then
    [[ $# == 2 && $1 == --uid ]] || fail 'expected --uid NON_ROOT_UID'
    uid=$2
  fi
fi
if [[ ! $uid =~ ^[1-9][0-9]{0,9}$ ]] || ((uid > 4294967294)); then
  fail 'the target UID must be a positive, non-root numeric UID (1–4294967294)'
fi
# Restrict ACL changes to one explicit mount. Nested mounts may contain
# unrelated data, including bind mounts backed by the same filesystem.
awk '
  $5 == "/data" { found++ }
  index($5, "/data/") == 1 { nested = 1 }
  END { exit !(found == 1 && !nested) }
' /proc/self/mountinfo || fail 'mount only the dedicated SourceLab data directory at /data; nested mounts are not supported'
[[ -f $root/sourcelab.toml && ! -L $root/sourcelab.toml ]] ||
  fail 'the mount does not contain an existing physical sourcelab.toml'

# An ACL applies to the inode; another hard link could be outside the mount.
# Refuse such files rather than modify an unrelated directory through an alias.
hardlink=$(find -P "$root" -xdev -type f -links +1 -print -quit) || fail "could not inspect the mounted data tree"
[[ -z $hardlink ]] || fail 'the mount contains a multiply linked regular file; no changes were attempted'

# Recalculating an ACL mask can broaden existing effective group rights.
# Leave custom access policies alone rather than guessing what they intend.
# Default ACLs are neither read into this policy nor modified by the helper.
if ! find -P "$root" -xdev \( -type d -o -type f \) -exec getfacl -c -a -n -P -- {} + |
  awk -F: -v uid="$uid" '
    $1 == "user" && $2 != "" && $2 != uid { unsafe = 1 }
    $1 == "group" && ($2 != "" || $0 ~ /#effective:/) { unsafe = 1 }
    END { exit unsafe }
  '; then
  fail 'could not inspect the mount, or an existing custom access ACL needs administrator review; no changes were attempted'
fi

if [[ $mode == check ]]; then
  printf '%s\n' "SourceLab data preflight passed for UID $uid; no files changed. ACL write support is verified by --apply."
  exit 0
fi

# setfacl can approximate a nonrepresentable ACL with mode bits on an
# unsupported filesystem. Probe only a disposable file before touching data.
probe=$(mktemp "$root/.sourcelab-acl-probe.XXXXXX") || fail 'the mount is not writable by the migration helper'
trap 'rm -f -- "$probe"' EXIT
if ! setfacl -m "u:$uid:rw" -- "$probe" ||
   ! getfacl -c -a -n -- "$probe" | grep -qx "user:$uid:rw-"; then
  fail 'this filesystem does not support POSIX ACLs; existing files were not modified'
fi
rm -f -- "$probe"
trap - EXIT

# Explicitly fail if ACLs are unsupported. No chown, chmod fallback, default
# ACL, symlink following, or copying. Repeating an interrupted run is safe.
# POSIX ACLs use the owner entry, not the named entry, for the owning UID.
# Do not add redundant named ACL entries to files the runtime already owns.
if ! find -P "$root" -xdev \( -type d -o -type f \) ! -uid "$uid" -exec setfacl -P -m "u:$uid:rwX" -- {} + ||
   ! find -P "$root" -xdev \( -type d -o -type f \) -uid "$uid" ! -perm -u=rw -exec setfacl -P -m "u::rwX" -- {} + ||
   ! find -P "$root" -xdev -type d -uid "$uid" ! -perm -u=x -exec setfacl -P -m "u::rwx" -- {} +; then
  fail 'the grant was not completed; keep SourceLab stopped, correct the reported storage error, and rerun'
fi
printf '%s\n' "SourceLab data access granted to UID $uid; ownership unchanged."
