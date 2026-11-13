# leetbub

A terminal UI for LeetCode built with Bubble Tea. Layout follows lazygit (numbered panes, focus borders, zoom), keys follow LazyVim (`<space>` leader with a which-key popup, `:` commands, vim-style editor).

```
╭─[1] Problems──╮╭─[3] Description──────╮╭─[5] Editor python3 1.two-sum.py──╮
│ ✓    1 Two Sum││ 1. Two Sum           ││ 1   class Solution:              │
│      2 Add Two││ Easy · Array, Hash … ││   1     def twoSum(self, …):     │
╰───────────────╯╰──────────────────────╯╰──────────────────────────────────╯
╭─[2] History───╮╭─[4] Tutor────────────╮╭─[6] Testcases │ Result──────────╮
│ ⇡ Accepted    ││ › you                ││ ✓ Accepted  Run · python3        │
╰───────────────╯╰──────────────────────╯╰──────────────────────────────────╯
 NORMAL  Editor  1. Two Sum                                 python3 │ ● you
```

## Install

```sh
go install github.com/jhaton/leetbub@latest
```

Requires Go 1.27+ (per `go.mod`). Cookie import needs the `sqlite3` CLI (preinstalled on macOS).

## Sign in

You can browse problems without signing in. Running and submitting code needs your LeetCode session cookies:

- **Automatic:** on first start leetbub reads `LEETCODE_SESSION` and `csrftoken` from Brave Origin, Brave, or Chrome. macOS asks for keychain access to "Brave Safe Storage" / "Chrome Safe Storage". Click *Always Allow* so it doesn't ask every time. Imported cookies go to `~/.local/share/leetbub/auth.json` (mode 0600). When they expire, leetbub imports them again.
- **Manual:** `<space>Li` opens a browser picker, and `<space>Lp` lets you paste the cookies.
- **Env/config:** set the `[leetcode]` keys in the config file, or `LEETCODE_SESSION` and `LEETCODE_CSRFTOKEN`.

## AI tutor

The tutor uses OpenRouter. Put your key in the `[ai]` section of the config file (`api_key`, and optionally `model`, default `anthropic/claude-sonnet-4.5`), or set `OPENROUTER_API_KEY` / `LEETBUB_MODEL`. It can read the problem, your code (with line numbers), your testcases, your recent run/submit results, and the official hints. By default it gives hints and guidance. It only writes a full solution when you ask for one (`<space>aS`). To put its last code block into the editor, press `p` in the Tutor pane or `<space>ap` anywhere. `u` undoes the change.

## Config

`~/.config/leetbub/config.toml` is created on first run:

```toml
language = "python3"                              # default language; :lang <slug> per problem
solutions_dir = "~/.local/share/leetbub/solutions" # <id>.<slug>.<ext>
editor = ""                                       # <space>e; falls back to $VISUAL, $EDITOR, nvim
auto_pairs = true                                 # auto-close ( [ { " ' `; toggle with <space>up
images = "auto"                                   # inline images: auto | on | off
invert_images = true                              # recolor for dark theme; false = original

[leetcode]
browser = "auto"   # auto | brave-origin | brave | chrome | none

[ai]
model = "anthropic/claude-sonnet-4.5"
```

Values in the config file win over environment variables. These variables only fill in settings the file leaves empty or commented out: `OPENROUTER_API_KEY`, `LEETBUB_MODEL` (or `OPENROUTER_MODEL`), `OPENROUTER_BASE_URL`, `LEETBUB_LANGUAGE`, `LEETCODE_SESSION`, and `LEETCODE_CSRFTOKEN`.

Other data lives in `~/.local/share/leetbub` (history, testcases, state) and `~/.cache/leetbub` (problem list, descriptions, images). XDG variables are honored.

## Voice tutor (optional)

`<space>vv` (or `:voice`) starts a voice-only tutor you talk to while you code. It uses NVIDIA's [PersonaPlex](https://research.nvidia.com/labs/adlr/personaplex), a model that listens and talks at the same time, running locally through [personaplex-mlx](https://github.com/mu-hashmi/personaplex-mlx) on Apple Silicon. It runs with PersonaPlex's stock teacher prompt ("You are a wise and friendly teacher…"), because longer problem-specific prompts confused it. Tell it which problem you're working on. It doesn't show text and doesn't touch the Tutor pane. The status bar shows `◉ <voice>` while it's live. Each start picks a random voice. Use `<space>vp` (or `:voice pick`) to audition the 18 presets and restart with the one you choose, then put your favorite in `voice`.

PersonaPlex can't call tools, so it can't see the problem or your code. Use the text tutor when you need that. Use headphones, because personaplex-mlx has no echo cancellation.

Setup, from the repo root:

```sh
./scripts/setup-voice.sh
```

The script:

- clones [personaplex-mlx](https://github.com/mu-hashmi/personaplex-mlx) into `.personaplex/` in this repo (git-ignored) and creates its Python 3.12 environment with `uv`
- checks that you can access NVIDIA's gated weights. If you can't, it walks you through accepting the [license](https://huggingface.co/nvidia/personaplex-7b-v1) and logging in to Hugging Face.
- adds a `[voice]` section to `config.toml`. If you already have one, it prints the `command` line to use instead.

It's safe to re-run. The 8-bit model needs about 10 GB of memory. The first start downloads about 16 GB of weights into `~/.cache/huggingface`. leetbub runs it with `-q 8`, because 4-bit weights make its speech incoherent. The resulting section looks like this:

```toml
[voice]
command = "/path/to/leetbub/.personaplex/.venv/bin/python -m personaplex_mlx.local -q 8"
voice = "random"  # or a favorite: NATF0-3, NATM0-3, VARF0-4, VARM0-4
```

## Images

Problem diagrams render inline in the Description pane in terminals that support the kitty graphics protocol (Ghostty, kitty, WezTerm). leetbub detects support at startup, or you can force it with `images = "on"`. Images are recolored to the Tokyo Night palette by default, keeping their hues. `<space>ui` toggles that, and `invert_images = false` makes the original colors permanent. In other terminals each image shows as a link. Press `I` in the Description pane (or `<space>pi`) to open an image in the system viewer. Inside tmux, inline images need `set -g allow-passthrough on`.

## Keys

`<space>` opens the which-key menu. `?` lists every binding.

| Key | Action |
| --- | --- |
| `1`–`6`, `tab`, `ctrl+h/j/k/l` | focus panes (in editor panes, digits are vim counts) |
| `+` / `<space>wm` | zoom pane |
| `<space>up` | toggle bracket/quote auto-pairing |
| `<space><space>` | fuzzy-find a problem |
| `/` | filter the list by number or fuzzy name; `/42⏎` opens #42 |
| `d` / `s` / `t` (Problems) | difficulty / status / tag filters |
| `<space>fl` / `:list` | narrow the list to one of your LeetCode lists or a study plan (LeetCode 75, Top Interview 150, SQL 50, …), in list order with section names |
| `<space>fS` / `:filter sql` | SQL (Database) problems; their inputs and outputs render as tables in the Result tab |
| `<space>r` / `<space>s` | run against the testcases / submit (asks first) |
| `<space>cl` / `:lang cpp` | change language |
| `<space>e` | open the solution in `$EDITOR`; reloads when you exit |
| `i`, `esc`, `hjkl w b e`, `dd yy p`, `u ctrl+r` | vim editing in the Editor and Testcases panes |
| `v` / `V`, then `y` `d` `c` `>` `<` `o` | visual select by character / line; yanks and deletes also go to the system clipboard, as with LazyVim's `clipboard=unnamedplus` |
| `[` `]` (pane 6) | switch between Testcases and Result |
| `enter` (History) | load that entry's code into the editor and show its result; code that would be lost is first saved as a `✎ Draft` entry |
| `H` / `I` (Description) | reveal the next official hint / open image in viewer |
| `i` (Tutor) | ask; `<space>ah` hint, `<space>ae` explain the result, `<space>ar` review |
| `:` | commands: `open`, `lang`, `run`, `submit`, `random`, `filter`, `list`, `ask`, `model`, `import`, `login`, `w`, `q`, … |
