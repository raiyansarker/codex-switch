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
GOBIN="$HOME/.local/bin" go install .
cx
```

If your shell can't find `cx`, add `$HOME/.local/bin` to `PATH` or set `GOBIN`
to a directory that is already on it. To try it without installing, run
`go build -o cx .` and `./cx`.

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
| `cx run work` | Start Codex as that profile |
| `cx run work resume --last` | Pass a Codex command and its arguments through |
| `cx delete work` | Confirm and delete a managed profile and its local data |
| `cx --version` | Print the Codex Switch version |

Use `cx delete work --yes` to confirm deletion in a script. To see the installed
Codex CLI version, run `cx run work --version`.

## Data and credentials

Managed profiles live in `~/.codex-profiles/profiles/`. Set
`CODEX_PROFILES_HOME` to an absolute path to change the storage root. Each
launch sets `CODEX_HOME` for the selected Codex process and clears inherited
OpenAI and Codex credential overrides. Organization-managed Codex policies
still apply.

Codex uses [file-based credential storage](https://learn.chatgpt.com/docs/auth#credential-storage)
for new profiles. Keep each profile's `auth.json` private. Deleting a managed
profile removes its local credentials, settings, and session history. Close any
Codex process using it before deleting it.

Set `NO_COLOR=1` to disable color in the picker.

## Homebrew

The planned tap is `raiyansarker/tap`. Once the tap and release are online:

```sh
brew tap raiyansarker/tap
brew trust --formula raiyansarker/tap/codex-switch
brew install raiyansarker/tap/codex-switch
cx
```

On versions of Homebrew without `brew trust`, skip the trust command. Homebrew
builds `cx` from source. Install the Codex CLI separately and keep it on your
`PATH`.

## Maintainer releases

CI builds and smoke-tests the CLI on macOS and Linux. To release a new version,
update the version in `main.go`, wait for CI on the default branch to pass,
then run the **Release** workflow from the Actions tab with that version.
The workflow creates a GitHub release with the source archive and its SHA-256
checksum. Update the tap formula's archive URL and checksum together. The tap
runs a Homebrew install and package test against the pinned archive.
