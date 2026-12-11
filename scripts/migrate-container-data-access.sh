#!/usr/bin/env bash
# Runs only in the disposable data migration image, never in the server.
set -euo pipefail

fail() { printf 'SourceLab data migration: %s\n' "$*" >&2; exit 1; }

root=/data
uid=10001
# Restrict ACL changes to one explicit mount. Nested mounts may contain
# unrelated data, including bind mounts backed by the same filesystem.
awk '
  $5 == "/data" { found++ }
  index($5, "/data/") == 1 { nested = 1 }
  END { exit !(found == 1 && !nested) }
' /proc/self/mountinfo || fail 'mount only the dedicated SourceLab data directory at /data; nested mounts are not supported'
[[ -f $root/sourcelab.toml && ! -L $root/sourcelab.toml ]] ||
  fail 'the mount does not contain an existing physical sourcelab.toml'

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
if ! find -P "$root" -xdev \( -type d -o -type f \) -exec setfacl -P -m "u:$uid:rwX" -- {} +; then
  fail 'could not grant access on this filesystem; inspect the ACL errors before starting SourceLab'
fi
printf '%s\n' 'SourceLab data access granted to UID 10001; ownership unchanged.'
