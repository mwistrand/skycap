# Skycap

Terminal-based product management assistant that guides developers from product ideas to actionable artifacts.

## Build

```sh
make build       # builds bin/skycap
make install     # installs to $GOPATH/bin
make test        # runs all tests
make release     # cross-compiles for macOS, Linux, and Windows
make clean       # removes build artifacts
```

## Usage

Launch the TUI:

```sh
skycap
```

Initialize a project directory (creates `.skycaprc`):

```sh
skycap init
```

Print the version:

```sh
skycap version
```

### TUI commands

| Command | Description |
|---------|-------------|
| `/init {product name}` | Create `.skycaprc` |
| `/product <new\|open\|list\|info>` | Manage products |
| `/feature <new\|open\|list\|info>` | Manage features within a product |
| `/status` | Show current product/feature context |
| `/clear` | Clear the chat view |
| `/help` | List available commands |
| `/exit` | Exit the terminal UI |

## Configuration

### Global config: `~/.skycap/config.toml`

```toml
[anthropic]
api_key = "sk-ant-..."

[defaults]
model = "claude-opus-4-6"       # default model
output_dir = "~/Documents/skycap" # default output directory
```

The API key can also be set via the `SKYCAP_ANTHROPIC_API_KEY` environment variable, which takes precedence over the config file.

### Project config: `.skycaprc`

Created by `skycap init` in a project directory. Links the directory to a Skycap product.

```toml
product = "my-product"

[output]
docs = "./docs/my-product"
stories = "./docs/my-product/stories"

[integrations]
jira_project_key = "PROJ"
```

### Context resolution

Skycap resolves the active product using this priority:

1. `.skycaprc` in the current directory or an ancestor
2. `~/.skycap/context.json` (persisted from the last `/product open` command)

## Data storage

Skycap stores all data in a SQLite database at `~/.skycap/skycap.db`. The schema is migrated automatically on startup.
