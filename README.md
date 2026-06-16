# code-reviewer-bot

A small, opinionated **AI code reviewer** for GitHub pull requests. When someone requests your review on a PR, the bot fetches the diff, asks GPT-5.1 (or any OpenAI-compatible model) to review it, validates the output, and posts a small set of **inline review comments** anchored to specific lines on the diff.

The bot is intentionally narrow:

- **Inline comments only.** No "request changes" verdicts, no summaries-on-steroids.
- **Trigger = "you were requested as a reviewer".** Won't spam PRs you weren't asked to look at.
- **Anchor validation.** Comments are only posted on `+` (added) lines, so GitHub's review API never rejects them.
- **Priority-tagged.** Every comment carries a `P0`–`P3` badge so reviewers can triage at a glance.
- **Cost-bounded.** Cap on files reviewed, comments per PR, and a draft-PR skip — the bot can't accidentally run a $50 review on a 200-file PR.

---

## How it looks in the PR

```
P1 — Race when retries run concurrently

The new retry path in `send_message_to_core` doesn't serialise
across the two callers in the same coroutine; the second
`execute_with_token_retry` call can clobber the first one's
backoff state.

Suggested fix:

    async with self._retry_lock:
        await execute_with_token_retry(...)
```

---

## Architecture

```
┌────────────────────┐
│ GitHub Action      │
│ (workflow_run on   │
│  review_requested) │
└─────────┬──────────┘
          │ runs ./bin/reviewer
          ▼
┌────────────────────────────────────────────────────┐
│ cmd/reviewer                                      │
│   • parse event JSON                               │
│   • filter on requested reviewer                   │
└─────┬──────────────────────────┬──────────────────┘
      │                          │
      ▼                          ▼
┌──────────────┐          ┌────────────────┐
│ internal/    │          │ internal/      │
│ github/      │          │ llm/           │
│  (Octokit +  │          │  (Provider     │
│  App JWT)    │          │   abstraction) │
└─────┬────────┘          └────────┬───────┘
      │                            │
      ▼                            ▼
┌──────────────┐          ┌────────────────┐
│ parser/      │          │ prompts/       │
│ (unified-    │          │ (system +      │
│  diff →      │          │  user prompt)  │
│  structured) │          └────────────────┘
└─────┬────────┘
      │
      ▼
┌──────────────────────────────────┐
│ review/orchestrator              │
│   • validate each model-emitted  │
│     comment against the actual   │
│     diff                          │
│   • post via Octokit              │
│   • emit summary                  │
└──────────────────────────────────┘
```

---

## One-time setup

### 1. Create a GitHub App

1. Go to **Settings → Developer settings → GitHub Apps → New GitHub App** ([direct link](https://github.com/settings/apps/new)).
2. Fill in:
   - **GitHub App name:** `code-reviewer-bot` (or your own).
   - **Homepage URL:** your profile or this repo's URL.
   - **Webhook:** uncheck "Active" — we don't need incoming webhooks.
3. **Repository permissions:**
   - Pull requests: **Read and write**
   - Metadata: **Read-only** (auto-selected)
4. Click **Create GitHub App**.
5. On the App's settings page:
   - Note the **App ID** (top of the page).
   - Under **Private keys**, click **Generate a private key** — save the `.pem` file.

### 2. Install the App on the repos you want reviewed

1. On the App's page, click **Install App** in the sidebar.
2. Pick the repos. (You can change this later.)
3. After install, the URL changes to `…/installations/<INSTALLATION_ID>`. **Note the installation ID**.

### 3. Configure secrets in this repo

Go to **Settings → Secrets and variables → Actions** and add:

| Secret | Value |
|---|---|
| `GITHUB_APP_ID` | The App ID from step 1. |
| `GITHUB_APP_PRIVATE_KEY` | The full contents of the `.pem` file (including `-----BEGIN RSA PRIVATE KEY-----` and `-----END RSA PRIVATE KEY-----` lines). |
| `GITHUB_INSTALLATION_ID` | The installation ID from step 2. |
| `OPENAI_API_KEY` | Your OpenAI API key (`sk-...`). |

Optionally add **variables** (Settings → Secrets and variables → Actions → Variables tab):

| Variable | Default | Purpose |
|---|---|---|
| `REVIEWER_LOGIN` | `Abdullah-Al-Mansur` | Only review PRs where this login is the requested reviewer. |
| `REVIEWER_MODEL` | `gpt-5.1` | Any OpenAI model id (`gpt-5.1`, `gpt-4.1`, `gpt-5-mini`, …). |
| `REVIEWER_MAX_INLINE` | `20` | Cap on inline comments per PR. |
| `REVIEWER_MAX_FILES` | `50` | Cap on files in the diff that get sent to the model. |
| `REVIEWER_SKIP_DRAFT` | `true` | Don't review PRs still in draft. |
| `REVIEWER_POST_SUMMARY` | `true` | Post a top-level PR summary comment in addition to the inline ones. |
| `REVIEWER_PRIORITIES` | `P0,P1,P2,P3` | Comma-separated priorities to actually post. Drop the ones you don't want. |

### 4. Verify

Run the **Setup GitHub App** workflow once from the Actions tab. It will mint an App JWT and hit `GET /app` to confirm the secrets are valid. You should see your App's name and id in the run log.

---

## Usage

Once the secrets are configured, the bot runs automatically:

> When someone opens a PR and **requests your review** (or `@assigns` you), the bot fetches the diff, asks the model, and posts inline comments on the PR within ~30 seconds.

To **manually re-run** for a specific PR (useful after a force-push), go to the Actions tab → **AI Code Reviewer** → **Run workflow** and fill in `owner`, `repo`, and the PR `number`.

---

## Using the bot as a reusable Action

You can also call this repo's Action from another repo's workflow:

```yaml
- uses: Abdullah-Al-Mansur/code-reviewer-bot@v1
  with:
    github_app_id: ${{ secrets.CR_GITHUB_APP_ID }}
    github_app_private_key: ${{ secrets.CR_GITHUB_APP_PRIVATE_KEY }}
    github_installation_id: ${{ secrets.CR_GITHUB_INSTALLATION_ID }}
    openai_api_key: ${{ secrets.OPENAI_API_KEY }}
    reviewer_login: 'your-github-username'
    model: 'gpt-5.1'
```

---

## Model choice

| Model | Quality on code review | Cost | Recommended for |
|---|---|---|---|
| `gpt-5.1` | Top tier | $$ | Default. |
| `gpt-4.1` | Very good | $ | Cheaper, slightly weaker on subtle bugs. |
| `gpt-5-mini` | Decent | ¢ | High-volume repos where you only want P0/P1. |

OpenAI's `gpt-5.1` is the best general-purpose code reviewer available right now. If you want even sharper reviews (and are willing to pay 3-5×), swap in a Claude Sonnet 4.5 or Claude Opus 4.8 provider — the `llm.Provider` interface is one switch case away from supporting them.

---

## Local development

```bash
# Run unit tests
go test ./...

# Run against a real PR (needs secrets in env)
export GITHUB_APP_ID=...
export GITHUB_APP_PRIVATE_KEY="$(cat ./key.pem)"
export GITHUB_INSTALLATION_ID=...
export OPENAI_API_KEY=sk-...
go run ./cmd/reviewer pr alice-labs llm-api 702
```

---

## Limitations

- **Inline-only.** No verdict submission ("approve / request changes"). Reviewers still have to make the call.
- **English-only prompts.** Multi-language code is fine; the prompt is in English.
- **One reviewer at a time.** `REVIEWER_LOGIN` is a single string. For team setups, fork and pass a comma-separated list.
- **No caching.** Every trigger re-reads the diff and re-calls the model. If you start running this on busy repos, the easiest optimisation is to gate on `pull_request.synchronize` and skip reviews when only documentation files changed.

---

## License

MIT.
