# Skycap

Terminal-based product management assistant that guides developers from product ideas to actionable artifacts.

## Why Skycap?

In a perfect world, there would be no developers and no product managers. Users would be able to get everything they need on their own. But we don't live in a perfect world. So the next world is one where developers work one-on-one with users to deliver what they need. However, for many reasons, that doesn't scale. So we have entire development teams with product managers who interact with end users on developers' behalf.

The quality of AI tools shifts this paradigm up one level. So there is an entire class of problems that do not require developers _or_ product managers. And there is an entire class of problems that no longer require development teams. However, it's not that simple. AI tools also shift product managers to the place of developers for some problems, such that product managers can use AI tools to deliver success without the aid of developers.

The fact is, in order to survive in the age of AI assistance, developers not only need to have experience with AI tools, they also need experience with product management. However, most of us have not spent our careers honing our product management skills. That's where Skycap comes in. Skycap is your product management mentor, guiding you through the process of determining market fit and therefore delivering success to your customers. Without those skills, we don't know what we don't know. Skycap aims to confront you with reality, by directing you to gather evidence from end users, do research, and make the hard decisions yourself. But more than that, Skycap tries to take some of the pain away by filling in some of the blanks for you.

Skycap can't possibly compensate for an expert product manager. But it aims to be the expert product manager you don't have on your team. If Skycap does its job well, at the very least you'll come prepared with the right questions. At best, you won't ever notice or care that you don't have a product manager on your team.

## Build

Building Skycap requires Go 1.27.4 or newer.

```sh
make build            # builds bin/skycap (SQLCipher, requires CGO)
make install          # installs to $GOPATH/bin (SQLCipher, requires CGO)
make test             # runs all tests with SQLCipher
make build-portable   # pure-Go build, no CGO, SQLite only
make test-portable    # runs tests against the pure-Go build
make release          # host-platform SQLCipher binary in dist/
make release-portable # cross-compiles pure-Go binaries for macOS, Linux, Windows
make clean            # removes build artifacts
```

The default build links SQLCipher in-tree (no system `libsqlcipher` needed at runtime) and requires CGO. Use the `*-portable` targets if you need a no-CGO build or are cross-compiling without a C toolchain. Those binaries omit SQLCipher and fall back to plain SQLite only.

## Usage

Launch the TUI:

```sh
skycap
```

Set up global configuration (API key, default model):

```sh
skycap setup
```

Initialize a project directory (creates `.skycaprc`):

```sh
skycap init
```

Reset data (with confirmation):

```sh
skycap reset                    # clear all data
skycap reset my-product         # clear a specific product
skycap reset my-product auth    # clear a specific feature
```

Print the version:

```sh
skycap version
```

### TUI commands

| Command | Description |
|---------|-------------|
| `/init {product name}` | Create `.skycaprc` |
| `/product <new\|open\|list\|info\|delete>` | Manage products (delete requires `confirm`) |
| `/feature <new\|open\|list\|info>` | Manage features within a product |
| `/evidence <paste\|file\|url\|...>` | Import and review sourced evidence |
| `/research <plan\|observe\|review\|history\|show>` | Plan and review feature research |
| `/outcome <plan\|baseline\|observe\|review\|show>` | Define and review feature outcomes |
| `/next <set\|show\|clear>` | Save the next consequential action |
| `/roadmap <context\|add\|move\|remove\|show>` | Set product direction and priorities |
| `/launch <create\|draft\|check\|update\|status\|show>` | Review launch readiness and adoption |
| `/artifact <open\|revise\|diff\|apply\|history\|discard\|import\|sync\|delete\|...>` | Iterate on working documents, delete documents, and track reviews |
| `/session <start\|checkpoint\|resume\|history\|reset>` | Manage AI conversation sessions |
| `/reset [product] [feature]` | Delete data (requires `confirm`) |
| `/status` | Show current product/feature context |
| `/provider [<name>]` | Show or switch AI provider |
| `/login [open\|device\|cancel]` | Sign in to ChatGPT, open the browser, or cancel sign-in |
| `/model [list\|<name>]` | Show, list, or switch models |
| `/generate <type> [topic]` | Generate an artifact (see below) |
| `/export <jira\|markdown\|brief> [path]` | Export artifacts or compact decision context |
| `/clear` | Clear the chat view |
| `/help` | List available commands |
| `/exit` | Exit the terminal UI |

To delete a project (called a product in Skycap), run `/product delete <slug>`. Review the warning, then run `/product delete <slug> confirm`. This permanently removes the product and its features, sessions, and artifacts. Generated files are removed only when their recorded filesystem identity still matches and no other product owns them. Shared, replaced, and unverified files, external references' files, and project configuration files such as `.skycaprc` stay on disk. Deleting the active product clears the active context; deleting another product preserves it.

Typing `/` in the prompt opens an autocomplete palette. Use the arrow keys to navigate, Tab or Enter to complete, and Escape to dismiss.

Scroll over the chat with your mouse wheel or trackpad, or use Page Up/Page Down to read earlier messages. New output preserves your position while you read; scroll back to the bottom to follow responses automatically. Click and drag across text to highlight it; hold the mouse at the chat's top or bottom edge to scroll and extend the selection beyond the visible messages. Releasing the mouse copies the entire selection to the system clipboard and shows a confirmation in the hint bar. Clipboard failures appear there too (Linux requires wl-clipboard, xclip, or xsel). Hold Shift to use your terminal's own selection instead; Skycap cannot detect or confirm those copies.

Outside the autocomplete palette, Up/Down recall the last 100 submitted commands and chats, including entries from previous runs. Down past the newest entry restores your unfinished draft. In multiline input, arrow keys move between lines; history navigation starts at the first or last visual line. Recalled entries stay editable. History is shared across products in the current database, uses its configured encryption, and is cleared by a full `/reset confirm` or `skycap reset`.

If the database is busy, Skycap skips saving that history entry and shows a warning so commands stay responsive. The entry remains available for recall during the current run.

### Evidence notebook

Stage pasted notes or a selected Markdown/text file with `/evidence paste <notes>` or `/evidence file <path>`. Skycap previews the exact material before `/evidence extract` sends it to the configured provider. Extracted quotations, observations, and inferences remain unaccepted until reviewed with `/evidence list`, `/evidence accept`, `/evidence correct`, or `/evidence discard`. `/evidence url <url>` stores a reference without retrieving it.

### Research loop

Start a feature research plan before intake is complete with `/research plan`. Save the method, participant fit, procedure, observable prediction, and decision rule before recording results. Use `/research observe`, `/research review`, `/research history`, and `/research show <plan-id>`; an inconclusive review remains unresolved but allows a follow-up activity. Interview guidance emphasizes recent behavior, workarounds, switching barriers, and avoiding leading questions.

### Outcome loop

Define one feature outcome with `/outcome plan`, including its user segment, baseline, target, observation window, source, owner, and a guardrail. If the baseline is not known yet, leave it empty and use `/outcome baseline <value>` when measured. Enter dated manual measurements with `/outcome observe`, then record whether to continue, change, stop, or keep learning with `/outcome review`. Use `/next set` to save the one consequential action, owner, reason, and review date shown when you return.

### AI-guided intake

Free-form text in the TUI is sent to the configured AI provider (Anthropic, Codex, Gemini, or Ollama) for an AI-guided intake conversation. The AI asks structured questions to fill in these fields for each product:

- **Problem statement** - what problem does this solve
- **Target user** - who exactly is the user
- **Core jobs** - what the user needs to accomplish
- **Out of scope** - what this product will not do
- **Success metrics** - how to measure success at 3 months

For features, the AI also gathers a **motivating scenario** and **acceptance criteria**.

Create a product with `/product new` to start an intake session; the AI immediately opens with a scenario-based question. `/feature new` starts a feature intake session and waits for your first message. You can also manage sessions with `/session start`, `/session checkpoint`, and `/session resume`.

### Artifact generation

Once intake is complete, generate artifacts with `/generate <type>`. Feature specs and stories use a recorded decision, accepted evidence, and explicit scope when available. Use `/generate spec --draft` or `/generate stories --draft` to create an explicitly incomplete draft before intake or a decision is complete; unresolved unknowns stay labeled.

| Type | Level | Description |
|------|-------|-------------|
| `prd` | Product | Product Requirements Document |
| `competitive` | Product | Competitive landscape analysis |
| `glossary` | Product | Domain terminology glossary |
| `deep-dive <topic>` | Product or Feature | Deep-dive brief on a specific topic |
| `research-brief` | Feature | Feature research brief |
| `spec` | Feature | Feature specification |
| `stories` | Feature | User stories with acceptance criteria |

Product-level artifacts require completed product intake. Feature-level artifacts also require a completed feature intake and an active feature (`/feature open <slug>`).

Generation uses the selected product and its intake readiness. Output is resolved in this order:

1. `output.docs` in a `.skycaprc` naming the selected product; this override must stay within that project.
2. Global `[defaults] output_dir`, with a `<product-slug>/` subdirectory. `~` expands to your home directory. Relative paths resolve from the matching project directory, or the current working directory when there is no matching project.
3. `./docs/<product-slug>/` when the global setting is empty, relative to the matching project directory or current working directory.

Skycap requires real directories along the artifact output path. Use `/export markdown <path>` to copy artifacts elsewhere. Product artifacts are written as `product.<type>.md`; feature artifacts go under `features/<slug>/<type>.md`. Changing output settings affects future generations; existing artifacts keep their recorded locations for export and reset.

### Working documents

Generation saves an initial Markdown revision in the database, writes the project file, and opens a document conversation if the current conversation and turn have not changed while saving. Otherwise, use `/artifact open <type-or-id>` to open it when ready. Answer its open questions in chat, then use this loop:

```text
/artifact open prd
Only personal workspaces are in scope. Shared workspaces can wait.
/artifact revise
/artifact diff
/artifact apply
```

`revise` uses the saved document and discussion to prepare a complete proposed revision. `diff` shows changes against its base revision. `apply` accepts the proposal, saves the next immutable snapshot, and updates the Markdown file. Open questions may remain unresolved. `/artifact discard` removes a pending proposal. Reopening a document restores its conversation and pending proposal across restarts. Commands accept an optional document type or full artifact ID; omit it to use the open document. Use the ID when several documents share a type, such as deep dives.

Use `@prd` in chat to load the latest saved PRD, or `@prd:v1` for an exact snapshot. `/artifact history` lists revisions and change summaries. Other generated document types support the same references and editing commands. References resolve within the current product and feature. Generated documents use the current saved PRD when one exists and record its revision. A later PRD revision flags those documents for review.

Delete a document with `/artifact delete prd` (or a full artifact ID). Omit the reference to delete the open document. Review the summary, then run the displayed `/artifact delete <id> confirm` command. This permanently removes the document record, revision history, pending proposal, and linked conversation, and flags dependent documents for review. The generated Markdown file is removed only if its recorded filesystem identity still matches and no other artifact owns it, following the same checks as reset. Shared, replaced, and unverified files, recovery backups, and registered external files stay on disk; deleting an external reference only removes its registration.

Generating again at the same recorded output location prepares a proposal for the existing document. Review and apply it before the saved file changes. Changing output locations creates a separate document at the new location.

If an editor changes the Markdown file, applying a proposal stops. `/artifact import` saves the editor's content as a new revision and clears the old proposal; revise again against that revision. `/artifact sync` explicitly replaces the project file with the latest database snapshot. Use it to recover if a revision was saved but its file could not be written. Existing generated documents with recorded source locations acquire v1 when first opened. Earlier contents that were overwritten before this workflow cannot be recovered.

Applying or synchronizing a document preserves the displaced file as `.skycap-document-*.bak` beside the Markdown file and reports its recovery path. This retains editor saves that race with publication, including writes through an already-open editor handle. If an editor publishes another file before Skycap can publish, that file stays in place and synchronization reports an error. Inspect and remove recovery files when no longer needed; reset leaves them intact. File synchronization preserves outstanding reviews. Use `/artifact resolve <id>` after addressing a review.

### Artifact review

Register an existing design or implementation with `/artifact register`, then mark the current source of truth with `/artifact source <id>`. Reset removes a generated file only when its recorded filesystem identity still matches and every record that owns its location is included in the reset. Files generated before schema 15, or on filesystems that cannot supply a durable identity, stay on disk after reset. Registered paths are external references: reset never deletes them, and Markdown export skips them. Changes to linked evidence or decisions flag affected documents without overwriting their files. Use `/artifact show` to inspect the reason, proposed revision, or stakeholder update draft, and `/artifact resolve <id>` after review.

### Exporting artifacts

Export generated artifacts with `/export`:

- **`/export jira`** pushes stories to Jira as issues. Requires an active feature with finalized stories generated in this checkout, Jira credentials in `config.toml` under `[integrations.jira]`, and a `jira_project_key` in the active product’s `.skycaprc`. The opened stories file must match its recorded generation identity; if another checkout replaces shared global output, regenerate stories in this checkout before exporting. Stories without a recorded identity also require regeneration on a filesystem supporting file identities. Remote Jira servers require HTTPS. Previously pushed stories are updated in place; new stories create new issues.
- **`/export markdown [path]`** copies all artifacts for the current product (and active feature, if set) to a target directory. When several generations share a destination, the newest one is exported. Regenerate artifacts from before schema 14 to record their source before exporting. The destination defaults to `.`.

## Configuration

### Global config

Run `skycap setup` to create the config interactively, or edit the file directly.

| Platform | Path |
|----------|------|
| Linux/macOS | `~/.config/skycap/config.toml` |
| Custom | `$XDG_CONFIG_HOME/skycap/config.toml` |

```toml
[defaults]
provider = "anthropic"            # "anthropic", "codex", "gemini", or "ollama"
model = "claude-opus-4-6"         # default model for the chosen provider
output_dir = "~/Documents/skycap" # artifacts go to <output_dir>/<product-slug>/

[storage]
backend = "sqlcipher"             # "sqlcipher" (default, encrypted) or "sqlite"

[anthropic]
api_key = "sk-ant-..."
# model = "claude-opus-4-6"          # optional per-provider default model
# reasoning_effort = "high"         # optional; must be supported by the model

[codex]
# model = "your-model-id"         # optional; choose from /model list after sign-in
# reasoning_effort = "high"

[gemini]
api_key = "your-gemini-api-key"
# model = "gemini-2.5-pro"
# reasoning_effort = "medium"

[ollama]
base_url = "http://localhost:11434"
# model = "llama3.2"
# reasoning_effort = "medium"     # only for a model with reasoning controls

[integrations.jira]
base_url = "https://myorg.atlassian.net"
email = "you@example.com"
api_token = "your-jira-api-token"
```

Set `reasoning_effort` alongside `model` in a provider's section to use both at startup and when switching to that provider. For example:

```toml
[codex]
model = "your-model-id"
reasoning_effort = "high"
```

The effort applies to that provider's configured model, including a model resolved from `[defaults].model` when it is the default provider. Omit `reasoning_effort` or set it to `""` to use the provider's default. Levels are model-specific and forwarded as written; use `/model list` to inspect the known choices. An effort without a configured model is not applied automatically.

`/model <name>` restores the configured effort when `<name>` matches the configured model; other models use their provider default. The picker preselects a supported configured effort for that model, while your current session's selection takes precedence. Picker changes, including “Provider default,” last for the session and do not rewrite the config. Restart Skycap to reload config changes.

#### API key storage

Provider API keys (Anthropic, Gemini) and the Jira API token are
stored in your OS keychain rather than in `config.toml`, under the service
name `skycap-api`. On startup any plaintext keys still present in
`config.toml` are migrated to the keychain and the plaintext fields are
cleared, so the `api_key`/`api_token` examples above are only a one-time
entry point — `skycap setup` writes straight to the keychain.

Each key is resolved in this order: environment variable, then keychain,
then the `config.toml` fallback. As with the database encryption key,
Linux needs a running Secret Service implementation (see below); if the
keychain is unreachable the plaintext fallback keeps Skycap working and a
warning is printed.

#### Environment variables

These environment variables take precedence over both the keychain and
config file values:

| Variable | Description |
|----------|-------------|
| `SKYCAP_PROVIDER` | AI provider (`anthropic`, `codex`, `gemini`, or `ollama`) |
| `SKYCAP_ANTHROPIC_API_KEY` | Anthropic API key |
| `SKYCAP_GEMINI_API_KEY` | Gemini API key |
| `SKYCAP_OLLAMA_BASE_URL` | Ollama server URL (default: `http://localhost:11434`) |
| `SKYCAP_STORAGE_BACKEND` | Storage backend (`sqlcipher` or `sqlite`) |

#### Debugging

Set `SKYCAP_DEBUG=1` to enable structured (JSON) debug logging; it is off
by default. In the interactive TUI the log is written append-only to
`skycap.log` in the data directory (`$XDG_DATA_HOME/skycap` or
`~/.local/share/skycap`) so it doesn't corrupt the screen; for non-interactive
commands (`skycap setup`, `skycap reset`, `skycap init`) it goes to stderr.
The file is not rotated, so delete it when you're done debugging.

### ChatGPT subscription via Codex

Install the [Codex CLI](https://learn.chatgpt.com/docs/cli) and ensure `codex` is on PATH. In Skycap:

```text
/provider codex
/login
```

When the sign-in panel is ready, run `/login open` to open your default browser and complete ChatGPT sign-in. Skycap waits for the browser callback, then opens the model picker with the models available to your account.

If the browser callback reports `state mismatch` or `invalid_request`, run `/login device`, then `/login open`, and enter the one-time code shown in Skycap. Device sign-in avoids the localhost callback; your account or workspace may require enabling device-code authentication in ChatGPT security settings.

Use `/login cancel` to stop a pending login and `/model list` to reopen the picker. After selecting a model with reasoning controls, choose its reasoning effort (such as low, medium, high, or other model-specific levels). Escape returns to the model list. The selected effort appears beside the model and applies to requests for the current app session.

The same picker supports Claude's advertised effort capabilities, [Gemini's documented thinking levels](https://ai.google.dev/gemini-api/docs/openai#thinking), and Ollama's advertised thinking controls. Models without known controls skip this step. Selecting “Provider default” leaves the setting to the provider. Gemini models absent from the supported catalog do not offer effort choices. Set `reasoning_effort` beside the provider's `model` in the global config to keep a default across app sessions.

Run `skycap setup` and choose `codex` to save it as your default; leave the model blank to choose after login.

Codex manages and refreshes credentials in Skycap's data directory (`~/.local/share/skycap/codex`, or `$XDG_DATA_HOME/skycap/codex`). This login is separate from your normal Codex CLI login. Skycap does not store a ChatGPT password or use an OpenAI API key. Subscription usage limits apply. The browser callback requires access to the machine running Skycap; remote terminals may need port forwarding.

The OpenAI API-key provider has been replaced by `codex`. Existing `provider = "openai"` configurations must be changed with `skycap setup`; old OpenAI model IDs are not migrated. Old OpenAI keychain entries are left untouched and can be deleted manually.

Skycap starts an ephemeral Codex thread per request and sends its saved conversation history. Codex uses a dedicated configuration directory with environment access disabled and a read-only sandbox. Its app-server protocol, including dynamic intake tools, is experimental; use a recent CLI (tested with 0.171.0). Codex controls output limits; Skycap's API-provider `MaxTokens` setting does not apply.

### Project config: `.skycaprc`

Created by `skycap init` in a project directory. Links the directory to a Skycap product.
New project configs inherit the global output location. To override it, set `output.docs` as below. Remove or empty an existing `output.docs` to inherit the global setting again.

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

1. Persisted context from the last product selected or created
2. `.skycaprc` in the current directory or an ancestor, when no product selection is saved

## Data storage

Skycap stores its database and runtime state in the XDG data directory:

| Platform | Path |
|----------|------|
| Linux/macOS | `~/.local/share/skycap/` |
| Custom | `$XDG_DATA_HOME/skycap/` |

The database (`skycap.db`) and session context (`context.json`) are
stored here. The schema is migrated automatically on startup.

### Backups

Before applying a pending schema migration to an existing database,
Skycap writes a consistent snapshot to `backups/skycap.db.v<N>.bak` under
the data directory, where `<N>` is the schema version before the
migration. This is your rollback target if a migration goes wrong or you
need to return to an older Skycap. Fresh installs and already-current
databases are not backed up.

Snapshots use the same backend as the live database, so under the
SQLCipher backend they are encrypted with the same key and need it to be
read. Filenames are keyed by version, so the set is bounded by the number
of schema versions a database has passed through; Skycap does not prune
them automatically, so remove old `.bak` files yourself once you no
longer need them.

### Encryption at rest

By default Skycap stores its database with **SQLCipher** (AES-256-CBC, HMAC-SHA512). The encryption key is generated on first run and stored in your OS keychain (macOS Keychain, Linux libsecret / Secret Service, or Windows Credential Manager) under the service name `skycap` and account `db-encryption-key`. No passphrase prompt is required (the keychain unlocks it transparently) and the key never touches disk outside the keychain.

To opt out of encryption, set `[storage] backend = "sqlite"` in the global config, or set `SKYCAP_STORAGE_BACKEND=sqlite`. Switching backends does not migrate data; the previous database file becomes inaccessible to the other backend. If you previously had a plaintext database, Skycap detects this and refuses to mis-open it as encrypted. It tells you to either keep using `sqlite` or back the file up and start fresh.

#### Linux Secret Service requirement

On Linux the keychain is provided by D-Bus and requires a running Secret Service implementation (`gnome-keyring`, `KWallet`, or `KeePassXC` with Secret Service enabled). Headless servers and minimal containers usually have none of these: if you see "OS keychain access timed out" or a D-Bus error at startup, set `SKYCAP_STORAGE_BACKEND=sqlite`.

#### Portable builds

The pure-Go `make build-portable` binary omits SQLCipher entirely. With it, you must set `backend = "sqlite"` (or `SKYCAP_STORAGE_BACKEND=sqlite`); any command that touches the database will otherwise fail with a clear error pointing at this requirement.
