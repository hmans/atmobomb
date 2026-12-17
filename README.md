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

Rows start with the highest rule score. Five blocks show the scale.
A dash means no score. **s** saves an account to your local safe list,
even in a dry run. Use `atombomb safe` to list entries and
`atombomb safe remove DID` to remove one.

Use **↑ ↓** to move and **Space** to select. **Enter** toggles details below
the list. **PgUp/PgDn** scrolls them. **o** opens the post in your browser.
**Tab** cycles through accounts, memes and the thread report.
In the report, **Enter** filters by rule, image or repeated text.
**Esc** clears the filter. **Ctrl+B** only acts on selected accounts in the filter.

In Memes, **+** ignores a meme, **-** preselects matching
accounts and **0** resets the rating. Other rules still apply.

Press **Ctrl+B** and confirm with **Enter**. **Esc** cancels the three-second
countdown. To apply public blocks, set `BSKY_APP_PASSWORD` to a Bluesky app
password and run `./atombomb --live POST_URL`.
