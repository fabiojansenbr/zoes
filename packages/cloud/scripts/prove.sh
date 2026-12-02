#!/usr/bin/env bash
# Runs zoes-api under `wrangler dev` against Postgres 17 in Docker and stub GitHub, Google and Apple, then drives it with scripts/prove.ts.
# Prints PASS or FAIL. Starts everything with fresh secrets and ports, and stops and removes only what it started.
set -euo pipefail
cd "$(dirname "$0")/.."

limit() { perl -e 'alarm shift; exec @ARGV' "$@"; }
# Its own process group, so stopping it also stops the workerd that wrangler spawns. An array, not a function,
# so that $! is the group's leader rather than a subshell.
background=(perl -e 'setpgrp(0, 0); alarm shift; exec @ARGV')
free_port() { node -e 'const s = require("node:net").createServer().listen(0, "127.0.0.1", () => { console.log(s.address().port); s.close(); })'; }

work=$(mktemp -d "${TMPDIR:-/tmp}/zoes-api-prove.XXXXXX")
container="zoes-api-prove-$$-$RANDOM"
groups=()
result=FAIL

cleanup() {
	for pid in "${groups[@]}"; do kill -TERM -- "-$pid" 2>/dev/null || true; done
	sleep 1
	for pid in "${groups[@]}"; do kill -KILL -- "-$pid" 2>/dev/null || true; done
	limit 60 docker rm -f "$container" >/dev/null 2>&1 || true
	if [ "$result" = PASS ]; then rm -r "$work"; else echo "logs kept in $work"; fi
	echo "$result"
}
trap cleanup EXIT

password=$(node -e 'console.log(require("node:crypto").randomBytes(16).toString("hex"))')
limit 600 docker run -d --name "$container" -e POSTGRES_PASSWORD="$password" -p 127.0.0.1::5432 postgres:17 >/dev/null
pg_port=$(docker port "$container" 5432/tcp | head -1 | sed 's/.*://')
database="postgres://postgres:$password@127.0.0.1:$pg_port/postgres"

# The image restarts Postgres once while it initialises, so retry the migration rather than probe readiness.
for attempt in $(seq 1 60); do
	if DATABASE_URL="$database" limit 15 node scripts/migrate.ts >"$work/migrate.log" 2>&1; then break; fi
	[ "$attempt" = 60 ] && { cat "$work/migrate.log"; exit 1; }
	sleep 1
done
cat "$work/migrate.log"
DATABASE_URL="$database" limit 15 node scripts/migrate.ts

export GITHUB_CLIENT_ID="proof-$RANDOM" GITHUB_CLIENT_SECRET=$(node -e 'console.log(require("node:crypto").randomBytes(20).toString("hex"))')
"${background[@]}" 300 node scripts/stub-github.ts >"$work/stub.port" 2>"$work/stub.log" &
groups+=($!)
for _ in $(seq 1 50); do [ -s "$work/stub.port" ] && break; sleep 0.1; done
stub="http://127.0.0.1:$(cat "$work/stub.port")"

# The Apple key pair: the Worker gets the private half as a secret, the stub checks client secrets with the public half.
export GOOGLE_CLIENT_ID="proof-google-$RANDOM" GOOGLE_CLIENT_SECRET=$(node -e 'console.log(require("node:crypto").randomBytes(20).toString("hex"))')
export APPLE_CLIENT_ID="proof.apple.$RANDOM" APPLE_TEAM_ID=PROOFTEAM1 APPLE_KEY_ID=PROOFKEY01
apple_private=$(node -e '
const { generateKeyPairSync } = require("node:crypto");
const { privateKey, publicKey } = generateKeyPairSync("ec", { namedCurve: "P-256" });
require("node:fs").writeFileSync(process.argv[1], publicKey.export({ type: "spki", format: "pem" }));
console.log(privateKey.export({ type: "pkcs8", format: "pem" }).trim().replace(/\n/g, "\\n"));
' "$work/apple-public.pem")
STUB_APPLE_PUBLIC_KEY=$(cat "$work/apple-public.pem") "${background[@]}" 300 node scripts/stub-idp.ts >"$work/idp.port" 2>"$work/idp.log" &
groups+=($!)
for _ in $(seq 1 50); do [ -s "$work/idp.port" ] && break; sleep 0.1; done
idp="http://127.0.0.1:$(cat "$work/idp.port")"

node --input-type=module -e '
const jwk = async (kid) => {
	const pair = await crypto.subtle.generateKey({ name: "Ed25519" }, true, ["sign", "verify"]);
	const { kty, crv, x, d } = await crypto.subtle.exportKey("jwk", pair.privateKey);
	return { kty, crv, x, d, kid };
};
const keys = [await jwk("proof-new"), await jwk("proof-old")];
const hex = Buffer.from(crypto.getRandomValues(new Uint8Array(32))).toString("hex");
console.log(`SIGNING_KEYS=\x27${JSON.stringify(keys)}\x27`);
console.log(`STATE_KEY=${hex}`);
' >"$work/dev.vars"
cat >>"$work/dev.vars" <<VARS
GITHUB_CLIENT_ID=$GITHUB_CLIENT_ID
GITHUB_CLIENT_SECRET=$GITHUB_CLIENT_SECRET
GITHUB_OAUTH_BASE=$stub
GITHUB_API_BASE=$stub
GOOGLE_CLIENT_ID=$GOOGLE_CLIENT_ID
GOOGLE_CLIENT_SECRET=$GOOGLE_CLIENT_SECRET
GOOGLE_BASE=$idp
APPLE_CLIENT_ID=$APPLE_CLIENT_ID
APPLE_TEAM_ID=$APPLE_TEAM_ID
APPLE_KEY_ID=$APPLE_KEY_ID
APPLE_PRIVATE_KEY="$apple_private"
APPLE_BASE=$idp
VARS

api_port=$(free_port)
inspector_port=$(free_port)
CLOUDFLARE_HYPERDRIVE_LOCAL_CONNECTION_STRING_HYPERDRIVE="$database" WRANGLER_SEND_METRICS=false \
	"${background[@]}" 300 node_modules/.bin/wrangler dev --ip 127.0.0.1 --port "$api_port" --inspector-port "$inspector_port" \
	--env-file "$work/dev.vars" --persist-to "$work/state" --show-interactive-dev-session=false >"$work/wrangler.log" 2>&1 &
groups+=($!)
api="http://127.0.0.1:$api_port"
for attempt in $(seq 1 120); do
	limit 5 curl -fs -o /dev/null "$api/.well-known/jwks.json" && break
	[ "$attempt" = 120 ] && { tail -30 "$work/wrangler.log"; exit 1; }
	sleep 0.5
done

if limit 120 node scripts/prove.ts "$api"; then
	result=PASS
else
	tail -30 "$work/wrangler.log"
	exit 1
fi
