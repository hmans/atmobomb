# atombomb

Review replies to a Bluesky post in a terminal. Select accounts by hand or
select the accounts that match your rules. The default mode cannot write blocks.

## Try it offline

```sh
mise install
go build -o atombomb .
./atombomb --demo
```

The demo uses fictional accounts and fixed scores. It needs no credentials.
Press Enter to skip the demo intro. Use `--no-motion` to disable animations.

The scan shows follow and block counts, downloaded replies, exclusions and
analysis progress. The burst means the review is ready. No accounts are selected.
Press **q** to cancel a scan. During a live write, **Ctrl+C** requests a stop.
Check Bluesky for any in-flight batch before retrying.

## Review a thread

Set `OPENROUTER_API_KEY` in your environment. If you do not have a local
configuration yet, copy the [example](atombomb.example.toml).

```sh
cp -n atombomb.example.toml atombomb.toml
```

Git ignores the local `atombomb.toml`. Enter your Bluesky handle at the top
of that file, before the first `[[rules]]` block.

```toml
handle = "alice.bsky.social"
```

The app reads `atombomb.toml` from the current directory on each run.
Use `--config path/to/file.toml` to select another file. If there is no
local file and you omit `--config`, the app uses built-in rules with no handle.
The `--account` flag takes precedence over `BSKY_HANDLE`, which takes precedence
over the file. The current version supports Bluesky-hosted PLC accounts.

```sh
./atombomb 'https://bsky.app/profile/example.org/post/POST_ID'
```

Replace the example URL with a post link. Put flags before the URL.
Use `--all` to include accounts below the rule thresholds.

**Dry runs use OpenRouter and can cost money.** Each uncached text reply
generates one Decisions request. It includes the reply, parent text, linked
post text and rule instructions. Context can include posts by protected accounts.
The app sends no images or credentials from Bluesky to OpenRouter.

### Local SQLite data

- The OS configuration directory contains `atombomb/accounts.db`. On macOS
  this is `~/Library/Application Support/atombomb/accounts.db`. It stores direct
  follows and blocks per account DID. It also keeps a history of blocks confirmed
  by Bluesky, including record URIs and CIDs when available. Deleting the file
  removes the local history. It does not undo blocks.
- The OS cache directory contains `atombomb/scores.db`. It stores scores,
  request hashes and public thread branches, including post text. Branches
  are reused only within the server's public cache lifetime, at most 30 seconds.
  Expired branches are removed at the next scan. Delete this file to clear
  cached replies and scores.

At startup the app checks your repository commit. A matching commit lets it
read both lists from SQLite. Any change, including an unrelated post or like,
causes a full refresh. If the repository changes during pagination, the app
retries once. A failed sync stops the scan.

### Review controls

| Key | Action |
| --- | --- |
| ↑ ↓ | Move between accounts or scroll in the detail view |
| ← → | Read other replies from this account |
| Enter / Esc | Show details with the post URL or return |
| Space | Toggle this account |
| a | Replace the selection with all accounts that match a text rule |
| n | Clear selection |
| b | Review the count and enter the confirmation screen |
| q | Exit without making changes |

The silo meter shows the fraction of accounts selected. A star marks a
selected row. Press **b** to check the selected handles, then use ↑ and ↓
to scroll the list. Each letter of `BLOCK` lights up as you type. Esc returns
to the review. The demo and dry run show a simulated result without writing.
Use an 80×24 terminal or larger for the full animation.

The reply label links to Bluesky in terminals with hyperlink support.
Check memes there. Photos and videos always trigger manual review.
The app scores only their accompanying text. A text match can select an
account with media when you press **a**.

## Customize the rules

Edit `atombomb.toml`. Use a unique ID for each rule,
a statement to evaluate, and a threshold above 0 and up to 1.
Each rule can have an optional `icon`, for example `icon = "💀"`. Icons appear
beside rule names. Changing them does not invalidate cached decisions.
Choose a Decisions model that supports `noul` questions. Threshold changes
reuse cached scores. A score is a model estimate. Check the original text.

## Apply blocks

Set `BSKY_APP_PASSWORD` to a Bluesky app password through your secret manager.
Keep it out of the repository. Run the review again with `--live`.

```sh
./atombomb --live 'https://bsky.app/profile/example.org/post/POST_ID'
```

Select accounts, press **b**, type **BLOCK** and press Enter. Blocks are public.
There is no undo command. You can unblock accounts on Bluesky.

The app excludes your account, the linked post author, direct follows and
existing direct blocks by DID. After confirmation it checks the session DID
and reads your follows again from your personal data server. It reuses cached
blocks only for the same commit. Each confirmed batch updates the local block
list and history together. If the server omits the new commit, the app
invalidates the cached lists.
Each batch of up to 100 writes requires the expected repository commit.
A concurrent change stops the batch. Earlier batches can already be in effect.
If a request fails, check Bluesky before you retry.

## Limits and tests

The linked post starts the scan. The app reads public replies and requests
incomplete branches again. Deleted, hidden, filtered or capped replies can be
missing. The gap indicator counts detected problems, not missing posts.
Quote posts outside the reply tree are out of scope.

```sh
go test -race ./...
go vet ./...
```

Optional integration tests:

- `go test -tags integration -run '^TestBluesky$' -v .` reads a public account
  and thread. It never writes to Bluesky or calls OpenRouter.
- `go test -tags integration -run '^TestOpenRouter$' -v .` sends one fictional
  example to OpenRouter if a key is present. It can incur a small charge.
