---
name: release
description: Release the latest main. Write CHANGELOG.md and the zoes.dev/changelog entry, push both, deploy the production API and push relay, then start the Release workflow. Only run on explicit /release.
disable-model-invocation: true
---

# Release

Invoking /release approves writing both changelogs, pushing them to `main`, deploying production and starting the release without asking. Stop if there is nothing to release or a required step fails and you can't fix it.

`.github/workflows/release.yml` tags `main` as `v<version>` and dispatches the macOS, Linux/Windows and iOS builds. It fails unless `CHANGELOG.md` on `main` has a `## <version>` section, so the changelog commit lands first.

## Steps

1. **Latest:** `git fetch --tags origin`. Everything below reads `origin/main`, never the local branch.
2. **Version:** the version given after /release, else the latest stable tag (`git tag --sort=-v:refname`, skipping `-` pre-releases) with its patch bumped: `v0.1.25` → `0.1.25` → `0.1.26`.
3. **Work tree:** don't touch the current checkout. `git worktree add --detach /tmp/release-<version> origin/main` and do steps 4–6 there.
4. **Draft:** `scripts/changelog-draft.sh <version>`. It adds one `- <subject>: (<hash>)` line per first-parent commit since the last stable tag.
5. **Prune:** drop lines that don't reach a user, matching `.github/release.yml`:
   - a PR (`(#N)` in the subject) labelled `type: internal`: check with `gh pr view N --json labels`;
   - a commit with no `(#N)`: direct pushes such as `Changelog for …` or skill/tooling tweaks.

   Keep the other lines as they are, in the script's order. If no line is left, remove the work tree and report there's nothing to release.
6. **Web entry and push.** Before deploying, complete these in the release worktree.
   - Prepend one entry to `releases` in `packages/web/src/pages/_releases.ts`. Use the exact `version` without `v` and today's `date` (`YYYY-MM-DD`). Preserve older entries. The first gets Latest and `changelog.astro` reads the full list of changes from the matching Markdown section.
   - Pick the most useful change from the retained PRs. Read its diff and write a short English sentence-case `title` and a `summary` of one to three sentences explaining what people can do now. For a fix, name the symptom and what works now. Leave PR numbers, hashes and internal details out of the copy.
   - For a feature people can try visually, include a small working demo like `0.1.104`. Import a feature-specific Astro component from `packages/web/src/components/` and set `Demo` on this entry. Use the existing UI kit, real labels, sample data and selectors scoped to this demo. Omit `Demo` for fixes and changes with no useful interaction.
   - Run `pnpm install --filter web --frozen-lockfile` and `pnpm --filter web build`. Check `packages/web/dist/changelog.html` for exactly one `id="v<version>"`, first with Latest, the right date, title and summary, and every retained PR link when there are multiple changes. Test any new demo at desktop and mobile widths. Fix failures before pushing.
   - Stage `CHANGELOG.md`, `packages/web/src/pages/_releases.ts` and any new demo files explicitly. Run `git diff --cached --check`, `git commit -m "Changelog for <version>"` and `git push origin HEAD:main`. If `main` moved, refresh both changelogs against the new commits and recheck before retrying.
7. **Deploy production:** the new apps talk to the production api (`api.zoes.app`) and push relay (`push.zoes.app`), so both go live before any build ships. Run both from `main`:
   - `gh workflow run deploy-cloud.yml --ref main -f environment=production` (applies migrations, then deploys the api)
   - `gh workflow run deploy-push.yml --ref main -f environment=production`

   Find each run with `gh run list --workflow <file> -L 1` and `gh run watch <id> --exit-status`. If either fails, show its failing log, remove the work tree and stop before step 8. Nothing is tagged yet; once the deploy is fixed and rerun, start step 8 with the same version.
8. **Release:** `gh workflow run release.yml --ref main -f version=<version>`. Find its run with `gh run list --workflow release.yml -L 1` and `gh run watch <id> --exit-status`; it only tags, so it takes seconds. If it fails, show the failing log (`gh run view <id> --log-failed`).
9. **Clean up:** `git worktree remove /tmp/release-<version>`.
10. **Report:** the version and tag, `https://zoes.dev/changelog#v<version>`, the two production deploy runs, the changelog lines, any lines dropped and why, and the URLs of the dispatched `Release macOS`, `Release Linux and Windows` and `Release iOS` runs (`gh run list -L 5`, those on `v<version>`). Don't wait for those builds; they take a while. If recent macOS runs failed because no runner picked the job up, say the macOS/iOS release may need a rerun.
