# atombomb

Review Bluesky replies in your terminal and block accounts in bulk.
Atombomb skips people you follow. **The default is a dry run.**

```sh
mise install
go build -o atombomb .
./atombomb --demo
```

Copy [atombomb.example.toml](atombomb.example.toml) to `atombomb.toml`, set
`handle`, and paste a Bluesky post URL in place of `POST_URL`.

```sh
./atombomb POST_URL
```

With `OPENROUTER_API_KEY` set, scans send text and images to OpenRouter
and can cost money, even in a dry run. Use `--local` to skip OpenRouter.

Reopen a thread to review saved replies while Atombomb checks for updates.
New candidates start unselected. Live blocks wait for a successful refresh.
Use `--cached` to skip the update.

Atombomb caches follows and blocks for six hours across threads. Run
`atombomb sync` to refresh both lists now. Atombomb always checks follows
again before it blocks anyone.

The meter, number and sort order use the highest rule or BAD score (0–1).
A dash means no score. **s** saves an account to your local safe list,
even in a dry run. Use `atombomb safe` to list entries and
`atombomb safe remove DID` to remove one.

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

Press **Ctrl+B** and confirm with **Enter**. **Esc** cancels the three-second
countdown. To apply public blocks, set `BSKY_APP_PASSWORD` to a Bluesky app
password and run `./atombomb --live POST_URL`.
