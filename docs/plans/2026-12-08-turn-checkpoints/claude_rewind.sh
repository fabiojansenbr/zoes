#!/usr/bin/env bash
# Prove Claude's --resume-session-at drops every turn after a given message.
# usage: claude_rewind.sh <empty dir>
set -euo pipefail
dir=$1
cd "$dir"
run() { claude -p --model haiku --output-format stream-json --verbose "$@"; }
codewords='Reply with only OK.'

run "Remember the codeword ALPHA. $codewords" > t1.jsonl
sid=$(jq -r 'select(.type=="system" and .subtype=="init") | .session_id' t1.jsonl | head -1)
a1=$(jq -r 'select(.type=="assistant") | .uuid' t1.jsonl | tail -1)
echo "session=$sid assistant-uuid-turn1=$a1"

run --resume "$sid" "Remember the codeword BETA. $codewords" > t2.jsonl
echo "turn2 session=$(jq -r 'select(.type=="system" and .subtype=="init") | .session_id' t2.jsonl | head -1)"

ask='List every codeword I gave you in this conversation, comma-separated, nothing else.'
run --resume "$sid" --resume-session-at "$a1" "$ask" > t3.jsonl
echo "rewound session=$(jq -r 'select(.type=="system" and .subtype=="init") | .session_id' t3.jsonl | head -1)"
echo "answer after rewind: $(jq -r 'select(.type=="result") | .result' t3.jsonl)"

run --resume "$sid" "$ask" > t4.jsonl
echo "answer without rewind (same original session): $(jq -r 'select(.type=="result") | .result' t4.jsonl)"
