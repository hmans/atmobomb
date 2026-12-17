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

Use **↑ ↓** to review suggestions, **Space** to change the selection,
**m** for more actions and **b** to check the final list.

To apply public blocks, set `BSKY_APP_PASSWORD` to a Bluesky app password
and run `./atombomb --live POST_URL`. After **b**, type `BLOCK` and press
**Enter**. **Esc** cancels the three-second countdown.
