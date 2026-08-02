#!/bin/bash
# adopt-projects.sh — bulk-register recently active repos with an opendray
# gateway. For each git repo under CODE_DIR with a commit in the last DAYS
# days, run the project scanner (POST /project-scan/run — writes the
# tech_stack/recent_activity docs, which lists the project), then finish
# with one knowledge sweep so Overviews draft for everything adopted.
#
# Usage:
#   OPENDRAY_ADMIN_PASSWORD_FILE=~/agentic/opendray/etc/admin-pass.txt \
#     scripts/adopt-projects.sh [CODE_DIR] [DAYS]
#
# Defaults: CODE_DIR=~/Personas/thehoff/code  DAYS=30  gateway http://127.0.0.1:8770
set -euo pipefail

GATE="${OPENDRAY_URL:-http://127.0.0.1:8770}"
CODE_DIR="${1:-$HOME/Personas/thehoff/code}"
DAYS="${2:-30}"
PASS_FILE="${OPENDRAY_ADMIN_PASSWORD_FILE:-$HOME/agentic/opendray/etc/admin-pass.txt}"

TOK=$(curl -s -X POST "$GATE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"${OPENDRAY_ADMIN_USER:-admin}\",\"password\":\"$(cat "$PASS_FILE")\"}" |
  python3 -c "import json,sys;print(json.load(sys.stdin)['token'])")
[ -n "$TOK" ] || { echo "adopt: login failed" >&2; exit 1; }

now=$(date +%s)
adopted=0 skipped=0 failed=0

for d in "$CODE_DIR"/*/; do
  d="${d%/}"
  [ -d "$d/.git" ] || { skipped=$((skipped+1)); continue; }
  last=$(git -C "$d" log -1 --format=%ct 2>/dev/null || true)
  [ -n "$last" ] || { skipped=$((skipped+1)); continue; }
  age=$(( (now - last) / 86400 ))
  [ "$age" -le "$DAYS" ] || { skipped=$((skipped+1)); continue; }

  name=$(basename "$d")
  code=$(curl -s -o /dev/null -w "%{http_code}" -X POST "$GATE/api/v1/project-scan/run" \
    -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
    -d "{\"cwd\":\"$d\"}")
  if [ "$code" = "200" ] || [ "$code" = "201" ]; then
    echo "OK    $name (last commit ${age}d ago)"
    adopted=$((adopted+1))
  else
    echo "FAIL  $name (scan HTTP $code)"
    failed=$((failed+1))
  fi
done

# One sweep: KB pages + per-project Overviews for everything now known.
curl -s -o /dev/null -w "sweep=%{http_code}\n" -X POST \
  -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' -d '{}' \
  "$GATE/api/v1/knowledge/kb/draft"

echo "adopted=$adopted skipped=$skipped failed=$failed"
