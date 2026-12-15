#!/usr/bin/env bash
# Run from a Linux Zoes development machine. See the README for prerequisites.
set -euo pipefail
src=$(git -C "${1:?pass a Zoes checkout with both commits}" rev-parse --show-toplevel)
base=9174676b18eb06ea7081736dfb715aaa2c2119f4
head=bd86630f791ad67e997de9ba6e077c76c8d60ced
dir=$(cd "$(dirname "$0")" && pwd)
run=$(mktemp -d "${TMPDIR:-/tmp}/zoes-chat.XXXXXXXX")
echo "Bench directory $run"
cd "$run"
cp "$dir"/*.{sh,py} .
git -C "$src" archive "$base" .ui-review/fixture | tar -x
ln -s .ui-review/fixture/chat chat
cp .ui-review/fixture/fixture.ts .
git apply "$dir/fixture.patch"
export CARGO_TARGET_DIR="$run/target"
for version in v1 v2; do
    ref=$base
    label=before
    if [[ $version == v2 ]];then ref=$head; label=after;fi
    mkdir "$run/$version"
    cd "$run/$version"
    git -C "$src" archive "$ref" packages/desktop packages/pocketd | tar -x
    ln -s "$src/third_party" third_party
    git apply "$dir/capture.patch"
    sed -i 's/pub(super) session: Session,/pub(crate) session: Session,/' packages/desktop/crates/pocket/src/chat/transcript.rs
    git -C "$src" show "$head:packages/pocketd/internal/agent/stream_cost_test.go" >packages/pocketd/internal/agent/stream_cost_test.go
    if [[ ${2:-} != --check ]];then
        (cd packages/pocketd && GOFLAGS=-buildvcs=false go test -c -o "$run/go-$label" ./internal/agent)
        (cd packages/desktop && cargo build --release --locked -p pocket --features cef,capture)
        cp "$CARGO_TARGET_DIR/release/pocket-desktop" "$run/desktop-$version"
    fi
done
cd "$run"
if [[ ${2:-} == --check ]]; then exit; fi
bash jobs.sh
bash control.sh
bash repeat.sh >repeat.log
python3 control-summary.py
python3 summarize.py
