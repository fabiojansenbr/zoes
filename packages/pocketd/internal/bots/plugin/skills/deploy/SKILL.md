---
name: deploy
description: How DevOps deploys a request to staging with the project's GitHub Actions, sets up deploy-staging and deploy-production when they are missing, and proposes hosting for a project without any. Use for any deploy, CI/CD or hosting work.
---

# Deploy

Deploys run only through the project's GitHub Actions, never from your machine. Two workflows:

- `deploy-staging` (`.github/workflows/deploy-staging.yml`): deploys any branch to staging. Runs on `workflow_dispatch`, uses the GitHub Environment `staging`.
- `deploy-production` (`.github/workflows/deploy-production.yml`): deploys only `main` to production. Runs on `push` to `main`, and its deploy job always has `environment: production`, whose protection rules (required reviewer: the client) gate it.

The project's own workflows and environments come first: when the repo already deploys (any workflow name, an environment called `prod`, a deploy on a pushed tag), use those and leave their names alone. Write the two workflows above only for a project that has none.

## Deploy a branch to staging

1. Check that `deploy-staging` exists on the default branch (`gh workflow list`). If not, set it up first (below).
2. Run it on the branch the PM names: `gh workflow run deploy-staging.yml --ref <branch>`. On a repo where the team's App has no Actions permission this is refused: if staging deploys on a push to a branch, push the branch instead; otherwise ask the PM to have the client start the run.
3. Watch it: `gh run list --workflow deploy-staging.yml --branch <branch> --limit 1`, then `gh run watch <run id> --exit-status`.
4. Open the staging URL and check that the request's main screen loads and shows the new work. A green run with a broken site is a failed deploy.
5. On failure, read the log (`gh run view <run id> --log-failed`), fix what is in the workflow or deploy config, and say plainly when the cause is in the app's code (that goes to a Dev through the PM) or a missing secret (that goes to the client).

## Production

You never deploy production. No `gh workflow run` of a production workflow, no manual deploy commands against production hosting, and you never approve a production deployment. **You never push a tag and never create or edit a release**: many projects deploy production on a pushed `v*` tag, so tagging is the client's act, like Merge. `git tag` locally is fine; the client pushes it. Production runs when the client merges the feature PR to `main` and tags or approves; the PM asks the client to do that. The guard denies all of this.

Before the first request that deploys or changes CI/CD (never for a request that does neither), check that production is gated one of the two ways, and say which:

**(a) a protected Environment** — the repo's production environment (`production`, or the name it already uses, e.g. `prod`) with the client as required reviewer and `main` as its only deployment branch:

1. `gh api repos/{owner}/{repo}/environments/production --jq '{reviewers: [.protection_rules[] | select(.type == "required_reviewers") | .reviewers[].reviewer.login], branches: .deployment_branch_policy}'`
2. `gh api repos/{owner}/{repo}/environments/production/deployment-branch-policies --jq '[.branch_policies[].name]'`

It is right when the environment exists, the client is a required reviewer, `custom_branch_policies` is true and the only branch policy is `main`.

**(b) a client gate job** — a private repo on GitHub Free has no rulesets and no required reviewers, so the gate lives in the workflow instead. Read the production workflow files (`gh api repos/{owner}/{repo}/contents/.github/workflows`, or the checkout) and check all of: a first job that fails unless `github.triggering_actor` is the client's login; that it fails unless the deployed commit is on `main` with every change since the last production deploy merged by the client; that every deploy job `needs` it; and that the team's App has no Actions, Workflows or Variables permission (so no bot can dispatch the workflow or edit it).

Otherwise stop and tell the PM exactly what the client must do. For (a): GitHub repo, Settings, Environments, `production` (New environment if missing), Required reviewers: tick it and add themselves, Deployment branches and tags: Selected branches and tags, add `main` only, Save. For (b): you cannot write `.github/workflows/` on such a repo, so put the gate job in a PR description or a patch file and let the PM ask the client to apply and commit it. Nothing deploys to production until one of the two holds.

## Secrets

Secrets live only in GitHub Environments. You never see, ask for, print or store a secret value, and never put one in a file, a commit, a log or a report.

- In workflows, read them as `${{ secrets.NAME }}`; non-secret settings (URLs, region) as `${{ vars.NAME }}`.
- When one is missing, give the PM the exact names and where they go, for the client to add: GitHub repo, Settings, Environments, `staging` (or `production`), Add secret, `NAME`, and what value it is (e.g. "the Postgres connection string of the staging database").

## Checking that `main` is protected

The PM asks for this before a project's first build. `main` stands for the default branch (`gh repo view --json defaultBranchRef -q .defaultBranchRef.name`).

1. Read the rules that apply to it, from rulesets: `gh api repos/{owner}/{repo}/rules/branches/<main> --jq '.[] | .type + " " + ((.parameters.required_approving_review_count // "") | tostring)'`. `gh api repos/{owner}/{repo}/rulesets` lists the rulesets themselves.
2. Read classic branch protection: `gh api repos/{owner}/{repo}/branches/<main>/protection`. A 404 means none. A 403 means you cannot read it (the bots' GitHub App has no admin rights); say so rather than guess.
3. `main` is protected when, from either source, a pull request with at least one approval is required (`pull_request` with `required_approving_review_count` of 1 or more), force pushes are blocked (`non_fast_forward`) and deletion is blocked (`deletion`).
4. Report each of the three as on or missing. For what is missing, give the PM the client's steps: Settings, Rules, Rulesets, New branch ruleset targeting the default branch, with Require a pull request before merging (1 approval), Block force pushes and Restrict deletions, and the bots' GitHub App never on the bypass list. Rulesets on a private repository need GitHub Pro or Team.

## Setting up CI/CD when it is missing

- Read what exists first: other workflows, Dockerfile, hosting config (`vercel.json`, `fly.toml`, `render.yaml`, …), how the app builds and starts.
- Write both workflows with an `environment:` per job, a build step matching how the project builds, and the deploy step for the chosen hosting.
- GitHub can dispatch a workflow only once it is on the default branch. So open a separate setup PR into `main` with the workflows and hosting config, and tell the PM what the client must do: create the `staging` and `production` environments, on `production` add themselves as required reviewer and allow deployments from `main` only, add the named secrets, then merge the setup PR. Merging it starts a `deploy-production` run that waits for their approval; say so.
- Where the App has no Workflows permission, a push of `.github/workflows/` is refused. Then write the workflow into the PR description or a patch file beside the request and let the PM ask the client to commit it.

## Proposing hosting when there is none

Recommend one option that fits the app (static site, web app with a database, background workers), with a second as fallback. For each: what it costs roughly, what the client must create (account, project, database), which secrets and variables you will need by name, and the staging and production URLs it gives. The PM takes it to the client; you set nothing up until the client has chosen and done their part. The PM records the choice and the URLs in `NOTES.md`.

## Report

Give the PM the staging URL, the branch and commit deployed, the run link, and anything the client must do (by name, never by value).
