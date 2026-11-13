#!/usr/bin/env bash
# Sets up leetbub's optional PersonaPlex voice tutor inside this repo
# (.personaplex/, git-ignored): clones personaplex-mlx, creates its Python 3.12
# environment, checks Hugging Face access to NVIDIA's gated weights (logging
# you in if needed), and adds a [voice] section to leetbub's config.
# Safe to re-run.
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="$repo/.personaplex"
py="$dir/.venv/bin/python"
cmdline="$py -m personaplex_mlx.local -q 8"
config="${XDG_CONFIG_HOME:-$HOME/.config}/leetbub/config.toml"

say() { printf '%s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

[[ "$(uname -s)/$(uname -m)" == "Darwin/arm64" ]] || say "warning: personaplex-mlx targets Apple Silicon Macs"
[[ "$dir" != *" "* ]] || die "the repo path contains spaces, which leetbub's voice command can't handle: $repo"
command -v git >/dev/null || die "git is required"
command -v uv >/dev/null || die "uv is required (brew install uv)"

# 1. personaplex-mlx checkout
if [[ -d "$dir/.git" ]]; then
	say "✓ personaplex-mlx already in $dir"
else
	git clone --quiet --depth 1 https://github.com/mu-hashmi/personaplex-mlx "$dir"
	say "✓ cloned personaplex-mlx into $dir"
fi

# 2. Python environment
[[ -x "$py" ]] || uv venv --quiet -p 3.12 "$dir/.venv"
uv pip install --quiet -p "$py" -e "$dir"
say "✓ Python 3.12 environment ready"

# 3. Hugging Face access (weights are gated behind NVIDIA's license)
has_access() {
	"$py" -c "from huggingface_hub import auth_check; auth_check('nvidia/personaplex-7b-v1')" >/dev/null 2>&1
}
if ! has_access; then
	say "PersonaPlex's weights are gated. In your browser:"
	say "  1. accept the license at https://huggingface.co/nvidia/personaplex-7b-v1"
	say "  2. create a read token at https://huggingface.co/settings/tokens"
	if [[ -x "$dir/.venv/bin/hf" ]]; then
		"$dir/.venv/bin/hf" auth login
	else
		"$dir/.venv/bin/huggingface-cli" login
	fi
	has_access || die "still no access to nvidia/personaplex-7b-v1; accept the license and re-run"
fi
say "✓ Hugging Face access to nvidia/personaplex-7b-v1"

# 4. leetbub config
if [[ -f "$config" ]] && grep -q '^\[voice\]' "$config"; then
	if grep -qF "command = \"$cmdline\"" "$config"; then
		say "✓ $config already uses this install"
	else
		say "! $config already has a [voice] section; point it at this install with:"
		say "  command = \"$cmdline\""
	fi
else
	mkdir -p "$(dirname "$config")"
	cat >>"$config" <<EOF

[voice]
# PersonaPlex voice tutor (<space>vv). Use headphones: no echo cancellation.
command = "$cmdline"
# random, or NATF0-3, NATM0-3, VARF0-4, VARM0-4 (audition with <space>vp)
voice = "random"
EOF
	say "✓ added [voice] to $config"
fi

say ""
say "Done. Start leetbub, put on headphones, and press <space>vv."
say "The first start downloads about 16 GB of weights into ~/.cache/huggingface."
