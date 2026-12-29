// A sidebar long in use, for its Active list: quiet (an ordinary week), quiet-worst (the longest and oddest of everything),
// quiet-one (a single session) and quiet-empty (no project). Ages are in minutes.
const HOUR = 60, DAY = 24 * HOUR, WEEK = 7 * DAY;

type Row = { title: string; ago: number; status?: "running"; waiting?: string; failed?: boolean; done?: boolean; merged?: boolean; pinned?: boolean; own?: boolean; provider?: string; model?: string; diff?: [string, number, number][] };
type Ref = { repo: string; row?: number | "own" };
type Section = { name: string; icon?: string; folded?: boolean; repos: string[] };

const agents = (repos: Record<string, Row[]>) =>
  Object.entries(repos).flatMap(([repo, rows]) =>
    rows.map((r, i) => ({ provider: i % 3 === 1 ? "codex" : "claude", model: i % 3 === 1 ? "gpt-6" : "claude-opus-5-6", ...r, status: r.status ?? "idle", id: `${repo}-${i}`, repo, branch: r.own ? undefined : `${repo}/s${i}` })));

const scenario = (repos: Record<string, Row[]>, more: { groups?: Section[]; pinned?: Ref[]; collapsed?: string[] } = {}) => ({
  repos: Object.keys(repos), agents: agents(repos), named: true, ...more,
});

const LONG = "Investigate why the nightly export job silently drops rows whose customer reference contains a non-breaking space, then backfill the last ninety days once";
const SCRIPT = "set -euo pipefail\npnpm install --frozen-lockfile\npnpm build\naws s3 rm s3://northwind-staging-assets --recursive\naws s3 sync dist s3://northwind-staging-assets";
const quiet = (n: number, from = 2): Row[] => Array.from({ length: n }, (_, i) => ({ title: `Tidy up module ${i + 1}`, ago: (from + i) * DAY }));

export const QUIET = {
  quiet: scenario(
    {
      storefront: [
        { title: "Checkout keeps the cart after a declined card", ago: 3, diff: [["src/cart.ts", 48, 12]] },
        { title: "Retry webhook delivery", ago: 1, waiting: "pnpm test --filter webhooks" },
        { title: "Move image resizing off the request path", ago: 0, status: "running" },
        { title: "Upgrade to React 19", ago: 2, status: "running" },
        { title: "Promo banner for the winter sale", ago: 5 * HOUR, merged: true },
        { title: "Trim the product page bundle", ago: 3 * DAY },
        { title: "Gift card balance page", ago: 6 * DAY },
        { title: "Size chart in a popover", ago: 2 * WEEK },
      ],
      payments: [
        { title: "Refund rounds down on split tenders", ago: 40, done: true },
        { title: "Stripe API version bump", ago: 4 * DAY },
        { title: "Idempotency keys for captures", ago: 9 * DAY },
      ],
      mobile: [
        { title: "Crash on resume after an update", ago: 2 * HOUR, failed: true },
        { title: "Haptics on the approval sheet", ago: 20 * HOUR, diff: [["src/sheet.ts", 31, 4]] },
        { title: "Dark mode icons", ago: 5 * DAY },
      ],
      docs: [{ title: "Rewrite the quickstart", ago: 3 * DAY, pinned: true }, { title: "Broken links report", ago: 8 * DAY }],
      infra: quiet(4), analytics: quiet(3, 4), "design-tokens": quiet(2, 9), playground: quiet(2, 20),
    },
    { groups: [{ name: "Work", icon: "🚀", repos: ["payments", "mobile"] }, { name: "Archive", repos: ["analytics", "design-tokens"] }], pinned: [{ repo: "infra", row: 1 }] },
  ),
  "quiet-worst": scenario(
    {
      "customer-data-platform-ingestion-service": [
        { title: LONG, ago: 1, waiting: SCRIPT },
        { title: `${LONG}?`, ago: 2, done: true, diff: [["src/generated/schema.ts", 9120, 4840]] },
        { title: "Fix", ago: 5, diff: [["a.ts", 1, 0]] },
        { title: "Fix", ago: 6 },
        { title: "تصحيح ترتيب الأسعار في صفحة الدفع عندما تكون العملة غير معروفة للمستخدم", ago: 7 },
        { title: "Sửa lỗi hiển thị số dư khi khách hàng đổi ngôn ngữ giữa chừng", ago: 8 },
        { title: "👩‍👩‍👧‍👦 onboarding: 家族アカウントの招待メールが届かない", ago: 9 },
        { title: "<b>Escape</b> &amp; render **titles** as text", ago: 10 },
        { title: "Clock ahead of this Mac", ago: -90 },
        ...Array.from({ length: 12 }, (_, i): Row => ({ title: `Shard ${i + 1} of the backfill`, ago: i, status: "running" })),
        ...quiet(28),
      ],
      "q": [{ title: "x", ago: 3 }],
      "legacy-monolith": [{ title: "Merged but not read yet", ago: 30, merged: true, done: true }, { title: "Merged and read", ago: 31, merged: true }, { title: "Merged and pinned", ago: 32, merged: true, pinned: true }],
      "folded-with-a-question": [{ title: "May I drop the table?", ago: 2, waiting: "psql -c 'drop table events'" }, ...quiet(2)],
      "all-quiet-a": quiet(3), "all-quiet-b": quiet(1), "pinned-project": quiet(6), "pinned-checkout": [{ title: "In the checkout itself", ago: 3 * DAY, own: true }, ...quiet(1)], empty: [],
    },
    {
      groups: [
        { name: "Northwind Industries Holdings — customer platform and data ingestion", icon: "🏭", repos: ["customer-data-platform-ingestion-service", "q", "all-quiet-b"] },
        { name: "Folded, one inside waits", folded: true, repos: ["folded-with-a-question", "legacy-monolith"] },
        { name: "Only quiet ones", repos: ["all-quiet-a"] },
        { name: "Nothing in it", repos: [] },
      ],
      pinned: [{ repo: "pinned-project" }, { repo: "customer-data-platform-ingestion-service", row: 0 }, { repo: "all-quiet-a", row: 2 }, { repo: "pinned-checkout", row: "own" }],
      collapsed: ["folded-with-a-question"],
    },
  ),
  "quiet-one": scenario({ storefront: [{ title: "Checkout keeps the cart after a declined card", ago: 3 * DAY }] }),
  "quiet-empty": scenario({}),
};
