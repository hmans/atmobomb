# atmobomb

Review direct replies to a Bluesky post in your terminal and block accounts in bulk.
**Live by default.** Confirmed blocks are public. Atmobomb skips people you follow.

```sh
mise install
go build -o atmobomb .
./atmobomb --demo
```

Copy [atmobomb.example.toml](atmobomb.example.toml) to `atmobomb.toml`, set
`handle`, and paste a Bluesky post URL in place of `POST_URL`.

```sh
./atmobomb --dry-run POST_URL
```

For live use, run `./atmobomb login` and approve **Create** and **Delete** for
`app.bsky.graph.block`. Sign in again if you previously granted only Create.
Then run `./atmobomb POST_URL`.

The system keyring stores one OAuth session. Use `atmobomb whoami` to
check the saved account and `atmobomb logout` to sign out. Dry runs skip login.

With `OPENROUTER_API_KEY` set, scans send text and images to OpenRouter
and can cost money, even in a dry run. Use `--dry-run --local` to simulate without OpenRouter.
`--local` alone still allows live blocks.

Reopen a thread to review saved replies while Atmobomb checks for updates.
New candidates start unselected. Live blocks wait for a successful refresh.
Use `--cached` to skip the update and force a dry run.

Atmobomb caches follows and blocks for six hours across threads. Run
`atmobomb sync` to refresh both lists now. Atmobomb always checks follows
again before it blocks anyone.

The meter, number and sort order use the highest rule or BAD score (0–1).
A dash means no score. **HIDDEN** marks an account with a direct reply hidden
by the thread author. This raises the review score to at least 0.50 without
selecting the account. Details mark the specific reply.

**s** saves an account to your local safe list,
even in a dry run. Use `atmobomb safe` to list entries and
`atmobomb safe remove DID` to remove one.

Use **↑ ↓** to move and **Space** to select. **Enter** toggles details below
the list. **PgUp/PgDn** scrolls them. **o** opens the post in your browser.
**Tab** cycles through accounts, memes and the thread report.
In the report, **Enter** filters by rule, theme, image or repeated text.
Themes use cached OpenRouter embeddings and titles. They never select accounts.
Set `theme_budget_usd = 0` above `[budget]` to use cached themes only.
The default $0.03 per scan counts toward the existing limits.
**Esc** closes details, returns to the same report row, then to all accounts.
**Ctrl+B** only acts on selected accounts in the filter.

In Memes, **/** searches by text and **r** ranks similar images. **Esc** resets.
OpenRouter embeds images and search queries. SQLite caches both vectors.
The default `[images]` setting `embedding_budget_usd = 0.02` counts toward
the run limit. Zero uses cached vectors only. The BAD score (0–1)
compares the closest BAD and GOOD images. With at least five other templates,
it discounts similarity common in your library. It never selects accounts.

**+** ignores a meme, **-** preselects matching
accounts and **0** resets the rating. Other rules still apply.

**Ctrl+B** checks the selection. **Enter** starts a three-second countdown.
**Esc** cancels. Dry runs check fresh follows, cached blocks and the safe list.
With `--cached`, the check uses local data only.

After a simulation, **r** clears the selection and returns to the thread.
**u** restores the selection and marks the run undone. **q** quits.

Use `atmobomb history` to find a block run and `atmobomb history 12` to
inspect run 12. `atmobomb undo 12` asks before removing matching blocks.
Omit the ID for the latest active run. After an interruption, repeat the
command with the same ID to resume.

For local simulations, use `atmobomb history --dry-run` and
`atmobomb undo --dry-run [ID]`. Neither command changes Bluesky.
