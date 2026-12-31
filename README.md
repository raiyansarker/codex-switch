# Codex Switch

**Switch ChatGPT accounts in the Codex CLI with one keystroke.**

Run `cx` from the directory you want to work in. Pick an account and Codex starts
in that directory with the account's saved login, settings, and local sessions.

```text
  Codex Switch

  ›  1  Default Codex
     2  personal
     3  work

  ↑/↓ Move   Enter Select   1–9 Quick select
  A Add profile   D Delete profile   Q Quit
```

## Install from source

You need Go 1.22 or newer, macOS or Linux, and the
[Codex CLI](https://developers.openai.com/codex/cli) on your `PATH`.

From the project directory, install `cx` into a directory on your `PATH`:

```sh
mkdir -p "$HOME/.local/bin"
GOBIN="$HOME/.local/bin" go install ./cmd/cx
cx
```

If your shell can't find `cx`, add `$HOME/.local/bin` to `PATH` or set `GOBIN`
to a directory that is already on it. To try it without installing, run
`go build -o bin/cx ./cmd/cx` and `./bin/cx`.

## Add and switch accounts

1. Run `cx` and press **A**. Give the profile a name such as `work`.
2. Choose **Sign in with ChatGPT** and select the account in your browser.
3. Repeat for any other accounts. Press a profile's number to launch it
   immediately, or use the arrow keys and Enter.

**Default Codex** uses your existing Codex setup. If your browser selects the
wrong account, switch accounts there or use `cx login work --device-auth`
after enabling device-code sign-in for the account.

## Commands

| Command | What it does |
| --- | --- |
| `cx` | Open the keyboard-driven picker |
| `cx add work` | Create a profile without signing in |
| `cx login work` | Sign in to a profile |
| `cx list` | List profiles |
| `cx usage [name] [--json]` | Show how much of each account's ChatGPT plan is left |
| `cx start [name...] [--dry-run] [--json]` | Start the 5-hour plan window on accounts that haven't used it |
| `cx share [name...]` | Link chat sessions across profiles into one pool |
| `cx chats [query]` | List shared sessions to resume from any profile |
| `cx run work` | Start Codex as that profile |
| `cx run work resume --last` | Pass a Codex command and its arguments through |
| `cx delete work` | Confirm and delete a managed profile and its local data |
| `cx --version` | Print the Codex Switch version |

Use `cx delete work --yes` to confirm deletion in a script. To see the installed
Codex CLI version, run `cx run work --version`.

## Check usage

`cx usage` asks ChatGPT how much of each signed-in account's Codex plan is left
and prints the 5-hour and weekly windows with their reset times. Use
`cx usage work` for one profile or `cx usage --json` in scripts. Profiles signed
in with an API key have no plan windows to report. The numbers come from an
undocumented ChatGPT endpoint using each profile's stored sign-in; a changed
endpoint or an expired sign-in shows up as a per-profile note (such as
"sign-in expired; run cx login work") instead of breaking the other profiles.

## Start the 5-hour window

ChatGPT starts a plan's 5-hour window at your first request, not when you sign
in. An untouched account keeps showing its full window as the reset, so it sits
on 100% and nothing counts down until you use it.

`cx start` sends one minimal request as every account whose window has not
started, which starts the countdown:

```sh
cx start --dry-run    # list the accounts that would be started
cx start              # start them, then print each window's new reset
```

Accounts that are already counting are reported and left alone, so running it
twice spends nothing. Partly used, limited, expired, signed-out, and API-key
profiles are skipped with a reason. Each warm-up is one short Codex turn that
writes no session files, so the shared chat pool stays clean; the cost lands on
the weekly window and leaves the 5-hour percentage at zero. Name a profile to
send the request to it even when its window is already counting.

## Share chat history across accounts

Run `cx share` once to link every profile's chat storage into one pool at
`~/.codex-profiles/shared/`. Profiles keep their own `auth.json`, so accounts
and their usage limits stay separate; the chats themselves, session names, and
prompt history become common. New profiles join the pool automatically, and
`cx share work` links a single profile.

Any shared session can then be continued under any account:

```sh
cx chats                         # list shared sessions, newest first
cx run work resume <session-id>
```

Codex's own resume picker only lists the current account's sessions, so use
`cx chats` to find sessions started under other accounts. Run `cx share` while
no Codex process is running; `cx share default` also brings your usual Codex
setup into the pool.

## Data and credentials

Managed profiles live in `~/.codex-profiles/profiles/`. Set
`CODEX_PROFILES_HOME` to an absolute path to change the storage root. Each
launch sets `CODEX_HOME` for the selected Codex process and clears inherited
OpenAI and Codex credential overrides. Organization-managed Codex policies
still apply.

Codex uses [file-based credential storage](https://learn.chatgpt.com/docs/auth#credential-storage)
for new profiles. Keep each profile's `auth.json` private. Deleting a managed
profile removes its local credentials and settings; shared chat history stays
in the pool for the other profiles. Close any Codex process using it before
deleting it.

Set `NO_COLOR=1` to disable color in the picker.

## Homebrew

The Homebrew formula lives in this repository. After its release is published,
tap this repository by URL and install:

```sh
brew tap raiyansarker/codex-switch https://github.com/raiyansarker/codex-switch.git
brew trust --formula raiyansarker/codex-switch/codex-switch
brew install raiyansarker/codex-switch/codex-switch
cx
```

On versions of Homebrew without `brew trust`, skip the trust command. Homebrew
builds `cx` from source. Install the Codex CLI separately and keep it on your
`PATH`.

## Repository layout

- `cmd/cx/` contains the command entry point and interactive picker.
- `internal/profile/` manages profile storage, locks, and Codex launches.
- `.github/` contains CI workflows and release tools.
- `Formula/` contains the Homebrew formula.

## Contributing and releases

Open a pull request against `main`. CI runs Go tests with the race detector,
checks the release version logic, and smoke-tests the CLI on macOS and Linux.
Use Conventional Commit titles, including the merge commit title if you squash.

| Change | Release |
| --- | --- |
| `fix:`, `perf:`, or `revert:` | Patch |
| `feat:` | Minor |
| `feat!:` or a `BREAKING CHANGE:` footer | Major |
| `docs:`, `test:`, `chore:`, or `ci:` alone | No release |

On the first passing push to `main`, the Release workflow starts at `v0.1.0`
if no stable release exists. Later pushes use the highest published stable
version as their base. GitHub Releases gets a versioned source archive and
its SHA-256 checksum. Local source builds report `cx dev`. Homebrew installs
report the published version.

The workflow verifies the release archive, tests the updated Homebrew formula
on macOS, and opens or updates a single formula PR in this repository.
Merge that PR to make the version available through `brew upgrade`.
In **Settings → Actions → General**, enable **Allow GitHub Actions to create and
approve pull requests** for the formula PR. If a release or formula job fails,
re-run the workflow. The existing published version is reused when there are no
new release-worthy commits.
