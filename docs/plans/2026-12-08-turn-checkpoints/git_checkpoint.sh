#!/usr/bin/env bash
# Prototype of a turn checkpoint: snapshot the work tree into a hidden ref with a scratch index,
# then restore it. Checks that the user's HEAD, index, stash and branch never change, that
# untracked files are kept and ignored ones are left alone, and times it on a big dirty repo.
# usage: git_checkpoint.sh <empty dir> <tracked files> <changed files>
set -euo pipefail
dir=$1 total=$2 changed=$3
export GIT_AUTHOR_NAME=spike GIT_AUTHOR_EMAIL=spike@example.invalid GIT_COMMITTER_NAME=spike GIT_COMMITTER_EMAIL=spike@example.invalid
cd "$dir"
git init -q -b main
mkdir -p src
for i in $(seq 1 "$total"); do printf 'line %s\n' "$i" > "src/f$i.txt"; done
printf 'node_modules/\n.env\n' > .gitignore
git add -A && git commit -qm base
for i in $(seq 1 "$changed"); do printf 'user edit\n' >> "src/f$i.txt"; done   # the user's own uncommitted work
git add src/f1.txt                                                                   # something staged
printf 'secret\n' > .env; mkdir -p node_modules; printf 'x\n' > node_modules/dep.js
before="$(git rev-parse HEAD) $(git write-tree) $(git stash list | wc -l) $(git branch --show-current)"

snapshot() { # $1 = ref
  local idx; idx=$(git rev-parse --git-dir)/zoes-checkpoint-index
  GIT_INDEX_FILE=$idx git read-tree HEAD
  GIT_INDEX_FILE=$idx git add -A -- :/
  local tree; tree=$(GIT_INDEX_FILE=$idx git write-tree)
  rm -f "$idx"
  git update-ref "$1" "$(git commit-tree "$tree" -p HEAD -m "zoes checkpoint $1")"
}

t0=$(date +%s%N); snapshot refs/zoes/checkpoints/s1/turn/1; t1=$(date +%s%N)
echo "capture with $changed changed of $total files: $(( (t1 - t0) / 1000000 )) ms"

# The agent's turn: edits, a new file, a deletion.
printf 'agent edit\n' >> src/f2.txt; printf 'new\n' > src/agent_new.txt; rm src/f3.txt
t0=$(date +%s%N); snapshot refs/zoes/checkpoints/s1/turn/2; t1=$(date +%s%N)
echo "capture after the turn: $(( (t1 - t0) / 1000000 )) ms"
echo "turn diff:"; git diff --stat refs/zoes/checkpoints/s1/turn/1 refs/zoes/checkpoints/s1/turn/2 | tail -4

after="$(git rev-parse HEAD) $(git write-tree) $(git stash list | wc -l) $(git branch --show-current)"
[ "$before" = "$after" ] && echo "OK: HEAD, index, stash and branch untouched" || { echo "FAIL: $before != $after"; exit 1; }

# Restore turn 1, but only the paths the turn changed (another session may own the rest).
t0=$(date +%s%N)
paths=$(git diff --name-only --no-renames refs/zoes/checkpoints/s1/turn/1 refs/zoes/checkpoints/s1/turn/2)
for p in $paths; do
  if git cat-file -e "refs/zoes/checkpoints/s1/turn/1:$p" 2>/dev/null; then
    mkdir -p "$(dirname "$p")"; git show "refs/zoes/checkpoints/s1/turn/1:$p" > "$p"
  else
    rm -f "$p"
  fi
done
t1=$(date +%s%N)
echo "restore of the turn's paths: $(( (t1 - t0) / 1000000 )) ms"
[ ! -e src/agent_new.txt ] && [ -e src/f3.txt ] && ! grep -q 'agent edit' src/f2.txt && echo "OK: agent's changes undone"
grep -q 'user edit' src/f4.txt && echo "OK: user's own edits kept"
[ -e .env ] && [ -e node_modules/dep.js ] && echo "OK: ignored files untouched"
git diff --quiet refs/zoes/checkpoints/s1/turn/1 -- && echo "OK: work tree equals checkpoint 1" || echo "work tree differs from checkpoint 1 (staged-index view)"
after2="$(git rev-parse HEAD) $(git write-tree) $(git stash list | wc -l) $(git branch --show-current)"
[ "$before" = "$after2" ] && echo "OK: HEAD, index, stash and branch still untouched after restore"
git log --oneline --all | grep -c checkpoint | xargs echo "checkpoint commits visible in git log --all:"
git log --oneline | grep -c checkpoint | xargs echo "checkpoint commits in the branch's log:"
