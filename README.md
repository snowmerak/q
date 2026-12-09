# Q v2

Q is a desktop and browser app for chatting with AI characters and giving them tasks. Create characters with their own personalities, start a one-on-one or group chat, and return to rooms with their conversation history.

## Install Q

Download an installer for your platform. Portable archives also include `q-desktop`, `q`, `llm-provider`, and `cdp-q-driver`. [Latest release and checksums](https://github.com/snowmerak/q/releases/latest)

| Platform | Installer |
| --- | --- |
| Windows x64 and ARM64 | Setup executable |
| macOS on Apple silicon | DMG |
| Linux x64 | DEB or RPM |

## Start your first chat

1. Open Q Desktop. In **Work Sessions**, click **Run** next to **Default**, then click **Open**.
2. Add and enable a model provider under **Settings → Providers**. Under **Models & Roles**, select a **Default Chat Model**.
3. Create or choose a character in **Characters**. Open **Rooms**, create a room with that character and a user persona, then send a message.

To run the web UI directly, start the server with `q serve` using the CLI from a release archive. With the default configuration, open the [local web UI](http://127.0.0.1:17070).

## Characters and tools

- **Characters and rooms** let you reuse character profiles across conversations. Rooms keep their conversation history, and characters can recall past exchanges they observed.
- **Tool Access** lets each character use all registered Q tools or only the tools you select. Q enforces the selection when a call comes in. Approval settings control when Q asks you before running a permitted tool.
- **Tools and integrations** cover files, shell commands, browser control, archive search, Loom artifacts, agent skills, and MCP servers.
- **Model providers** include OpenAI-compatible endpoints, Anthropic, Gemini, Codex App Server, and agents that use ACP.

On the `v2` branch, you can also give a character an optional **Role**. It appears after the name, as in **Jian (Research)**, in the character list, participant picker, and room header.

## Work sessions and storage

Each work session has its own configuration, characters, personas, rooms, and local storage. **Default** uses the data directory itself. Named sessions live under `work-sessions/<name>/`. Q stays in the system tray and keeps the session running after you close its window. Use **Stop** to stop one session or **Quit Q** to stop all of them.

The following command opens a named session called `writing`.

```bash
q serve --work-session writing
```

Q creates the session with local storage defaults on first use. A named session with a blank listen address gets an available loopback port. The server prints its URL on startup.

Q uses `~/.q/` as its data directory by default. Set `Q_DATA_DIR` or pass `--data-dir` to use a different location. The default storage stack uses SQLite, Bleve, and local artifact files. PostgreSQL, MySQL, OpenSearch, and S3-compatible artifact storage are available through configuration. Use **Settings → Storage & Server** to enable the optional **Mobile Web** listener for rooms and approvals on another device. [Configuration and storage reference](./docs/specs/config-and-storage.md)

## Build from source

Use the Go version declared by the repository, plus Node.js 24 and pnpm 12 as used in CI. Run these commands from the repository root. [Go module](./go.mod) · [CI workflow](./.github/workflows/ci.yml)

```bash
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go run ./cmd/q serve
```

The web build generates `web/dist`, which the Go binaries embed. The server and Wails desktop app share the Go core in `pkg/app`. The desktop shell lives in its own Go module under `desktop/`.

With Task installed, run `task build:desktop` to build the desktop app, `task build:all` for all binaries, or `task test:all` for the project checks. [Taskfile](./Taskfile.yml) · [Desktop build dependencies](./.github/workflows/release.yml)

## Documentation

- [Product requirements](./docs/prd.md)
- [Project blueprint](./docs/blueprint.md)
- [Architecture decision records](./docs/adr/README.md)
- [Configuration and storage](./docs/specs/config-and-storage.md)
- [HTTP API and events](./docs/specs/api-and-events.md)
- [Runtime and tools](./docs/specs/runtime-and-tools.md)
