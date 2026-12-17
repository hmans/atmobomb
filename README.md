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
analysis progress. The account list opens as soon as the scan finishes. Accounts that meet a rule threshold or match a suggested meme are preselected.
Review the reasons before confirming. Press **n** to clear the selection.
Press **q** to cancel a scan. During a live write, **Ctrl+C** requests a stop.
Check Bluesky for any in-flight batch before retrying.

## Review a thread

For AI scoring, set `OPENROUTER_API_KEY` in your environment. If you do not have a local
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

Replace the example URL with a post link. Cobra accepts flags before or after the URL.
Use `--all` to include accounts below the rule thresholds.

**Dry runs can cost money.** With a key, Atombomb sends uncached text
replies to OpenRouter along with their parent, the linked post and your rules.
Context can include posts by protected accounts. Bluesky credentials stay local
to the Bluesky connection.

### Reuse a thread

Each normal run checks for changes immediately, even after a recent scan.
Use `--cached` to review the saved snapshot and see its timestamp. Account resolution and follow checks still run. The app
reapplies current exclusions and reuses matching decisions. Changes to
thresholds or icons do not require new AI calls.

| Option | Behavior |
| --- | --- |
| `--cached` | Require an existing snapshot, skip thread refresh and OpenRouter. Account checks and missing image downloads still use Bluesky. |
| `--local` | Check for updates without making new model requests. |
| `--live` | Fetch the thread again before review. Cannot be combined with `--cached`. |

On refresh, Atombomb checks known posts in groups of up to 25, including
nested replies. Bluesky returns full post views in these checks. Atombomb
requests child lists for changed and newly discovered branches. Deleted
posts drop out. This is a best-effort snapshot. An unchanged child count
can hide changes, especially in incomplete branches. A failed refresh
leaves the previous snapshot intact.

### Images and local review

```sh
./atombomb --local  'https://bsky.app/profile/example.org/post/POST_ID'
./atombomb 'https://bsky.app/profile/example.org/post/POST_ID'
```

- `--local` prohibits OpenRouter requests. Bluesky and its image CDN still
  supply the thread and previews. This mode also applies without an API key.
- By default, Atombomb sends reduced JPEGs with the reply to OpenRouter.
  Use `--images=false` or set `enabled = false` under `[images]` for text-only
  AI. Local mode takes precedence. Image scoring uses the same rules as text.
- Each available image gets a category and model confidence in the same
  request as the reply scores. Categories are Mocking meme, Threat, Reaction,
  Screenshot, Photo, Illustration and Other. These labels do not select accounts.
  Press **Enter** to compare scores for the whole reply with your rule thresholds.
  To flag specific memes, describe the image and its intended use in a rule
  in `atombomb.toml`. Use **m** to open the image menu.
- The terminal previews up to four images per reply. Use **i** on a media
  reply to enlarge it, then **← →** for more pictures. Video and GIF support is limited to
  available Bluesky CDN thumbnails. External media and unsupported embeds
  may require opening the linked post. The app does not analyze motion.
- **Select group once** adds the accounts to this review. **Label similar images** saves the current 64-bit perceptual hash for
  future scans on this machine. Saved matches get a 🧬 label. Neither action
  writes to Bluesky. A match can be wrong, especially on simple or cropped art.
- Set `[images.similarity].max_hamming_distance` from 0 to 16. The default
  is 8 differing bits. Lower values are stricter. Similarity never replaces
  a model decision. Only identical model requests reuse scores.
- Try **j j** after the intro in `./atombomb --demo` for a test image.
  Demo mode never saves fingerprints.

### High-resolution terminal previews

Atombomb probes Kitty and Ghostty for graphics support on startup.
With a positive reply and true color, the app sends the existing JPEGs
as PNGs at their cached resolution. The gallery, meme groups and **i**
use the same renderer. No additional downloads or model calls are needed.

The default `--graphics auto` keeps the block preview if the terminal
does not reply or if tmux or screen is detected. `--graphics blocks`
disables the probe. `--graphics kitty` skips the probe and assumes a direct
terminal with [Kitty Unicode placeholders](https://sw.kovidgoyal.net/kitty/graphics-protocol/#unicode-placeholders).
True color is required for image IDs. Use the block mode if images appear blank.

### Automatic meme groups

Atombomb groups identical JPEGs and near matches locally. The most frequent
copy represents each group. After rule scoring, the app sends one image per
unknown group to GPT-4o mini through OpenRouter, up to four groups per call.
Large groups go first. The model supplies a template name or a description.
The app combines groups with matching normalized template names. Names and
similarity can be wrong. Inspect the variants before you select a group.

Review always opens on accounts. Each row shows the strongest reason and a
count of additional findings. Press **Enter** for the other reasons. Rule
matches come first in score order, then suggested memes, then other images
by frequency. Percentages next to image categories indicate recognition
confidence only. They never trigger selection.

Press **m** to open the menu. Use **↑ ↓** and **Enter** to choose
**Always select this meme** or **Ignore this meme**. To undo a saved
choice, select **Reset meme preference** on that image. With multiple
images the arrow marks the target. Use **i** and **← →** to choose another.
Changes apply in place. The next scan sorts again and hides ignored images
as reasons. Independent rule matches still count. Use `--all` to revisit
ignored accounts. Named templates match by normalized name. Unnamed groups
match by the representative JPEG digest, which can change across scans.

SQLite stores overrides per Bluesky account. Demo changes last for one session.
Optional defaults in `atombomb.toml` apply until overridden.

```toml
[[memes]]
name = "Silence, Brand!"
icon = "🦀"
action = "suggest" # or "ignore"
```

Press **Tab** to switch between accounts and groups.
Use **↑ ↓** to choose a group, **← →** to inspect its images and **Enter** to
jump to the reply. **Space** marks all accounts in the group. If all are
already marked, it clears them. Each account appears once in the confirmation
list even if it posted several images. Grouping alone never selects an account.

The default `meme_budget_usd = 0.05` under `[images]` is part of the run
budget. Set it to zero to reuse saved names and skip new naming requests.
The original reply scoring still runs. Use `--local` for zero AI spend.
With `--images=false`, grouping is local and names are hidden.

### Spending limits

```toml
[budget]
max_per_run_usd = 0.25
max_per_day_usd = 1.00
max_per_month_usd = 5.00
```

Defaults apply to old configs. Zero in any field disables paid requests.
Press **$** during review for run, UTC day and UTC month totals. Image
costs include the accompanying text. Totals include outstanding reservations.

Before the first paid request per model per run, Atombomb checks the public
endpoint prices. For Decisions it requires a single provider, a known context size, at most
$0.02 per million input tokens and zero extra charges. It requests that
provider with fallbacks off. Before each call it reserves a full context at
that ceiling in SQLite. This can stop a scan early. Concurrent processes
using the same database share the day and month totals.

For meme names, the app pins the OpenAI endpoint and disables fallbacks.
It reserves up to $0.0195072 per batch for 128,000 input tokens at $0.15
per million and 512 output tokens at $0.60 per million. If the remaining
budget cannot cover that reservation, the app keeps the local groups.

The reported cost replaces the reservation. Missing cost data, unsupported
rates and insufficient funds stop new calls for that run. Interrupted calls
retain their reservations. Unscored replies remain available for review.
These are local limits. Provider price changes, billing discrepancies, other
devices and unrelated API calls fall outside their control. Use a separate
limited OpenRouter key as a second safeguard. For zero API spend use `--local`.

### Local SQLite data

- The OS configuration directory contains `atombomb/accounts.db`. On macOS
  this is `~/Library/Application Support/atombomb/accounts.db`. It stores direct
  follows and blocks per account DID. It keeps image digests, fingerprints,
  template names and short descriptions across threads. It also keeps a history of blocks confirmed
  by Bluesky, including record URIs and CIDs when available. Deleting the file
  removes the local history, saved meme hashes and budget ledger. It does not undo blocks.
- The OS cache directory contains `atombomb/scores.db`. It stores scores,
  request hashes, public post snapshots and thread branches. Snapshots include
  reply text, parent links and media references. They expire after seven days
  and are removed on the next scan. Short-lived HTTP branch entries
  are reused only within the server's public cache lifetime, at most 30 seconds.
  Expired branches are removed at the next scan. Delete this file to clear
  cached replies, scores and reduced images. With `[images]` → `cache = true`
  (default), image entries expire after seven days and are cleaned on the
  next scan. Turn this off to skip disk reads and writes for image bytes.

At startup the app checks your repository commit. A matching commit lets it
read both lists from SQLite. Any change, including an unrelated post or like,
causes a full refresh. If the repository changes during pagination, the app
retries once. A failed sync stops the scan.

### Review controls

| Key | Action |
| --- | --- |
| ? | Open the keyboard guide. Use ↑ ↓ to scroll and Esc to return. |
| ↑ ↓ | Move between accounts or scroll in the detail view |
| ← → | Read other replies from this account |
| Enter / Esc | Show details with the post URL or return |
| Space | Toggle this account |
| m | Open the menu. Use ↑ ↓ to move, Enter to choose and Esc to cancel. |
| b | Review the count and enter the confirmation screen |
| q | Exit without blocking. Saved preferences remain. |

Optional shortcuts for menu items include **i** for zoom, **Tab** for groups,
**$** for costs, **n** to clear the selection and **a** to restore automatic picks.

The green bar shows the fraction of accounts selected. The animated Geiger counter and green particles respond to the selection. CPM is a visual effect. A star marks a
selected row. Press **b** to check the selected handles, then use ↑ and ↓
to scroll the list. Each letter of `BLOCK` lights up as you type. Esc returns
to the review. Enter starts a three-second countdown. Press Esc during
the countdown to abort and keep your selection. The countdown stays active
with `--no-motion`. The demo and dry run never write blocks. The explosion
plays after a successful live write with at least one confirmed block, or
as a simulation in the demo.
Use an 80×24 terminal or larger for the full animation.

The reply label links to Bluesky in terminals with hyperlink support.
Media replies remain visible unless ignored. Saving a fingerprint with **Label similar images** does not select accounts.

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

Select accounts, press **b**, type **BLOCK** and press Enter. The live write starts after the countdown. Blocks are public.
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
  and thread and checks a public image. It never writes to Bluesky or calls OpenRouter.
- `go test -tags integration -run '^TestOpenRouter$' -v .` sends a synthetic
  smiley to OpenRouter if a key is present. It uses the embedded defaults and
  local budget ledger and can incur a small charge.
