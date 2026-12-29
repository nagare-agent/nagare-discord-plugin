# Nagare Discord Plugin

Discord bot that bridges Discord channels to Nagare chat sessions. Built on the
v2 plugin SDK, contracts and message types.

Each Discord channel maps to one plugin session through a chat channel: the
plugin prepares the channel on the first message, forwards user text into the
session, then buffers the agent's streamed reply chunks and sends the completed
answer back to Discord as plain text (split at Discord's 2000 UTF-16 code-unit
limit).

Tool approvals requested by the agent arrive as an Approve/Reject button row on
a message in the channel; decisions can also be sent with slash commands.
Approvals stay pending until you answer them and are scoped to the channel that
received the request.

## Discord setup

Create an application in the Discord Developer Portal, add a bot, and enable:

- **Message Content Intent** (privileged intent, required to read message text)

Invite the bot with the `bot` and `applications.commands` scopes and these
minimum permissions:

- View Channels
- Send Messages
- Send Messages in Threads
- Read Message History
- Embed Links

The gateway uses the Guild Messages, Direct Messages and Message Content
intents.

## Commands

- `/start`, `/help`, `/ping` - greeting and health check
- `/chat-id` - print the current channel ID
- `/reset` - clear the session history for this channel
- `/model-providers` - list configured model providers
- `/approve <request-id>` / `/reject <request-id>` - answer a tool approval

In server channels the bot only answers messages that mention the bot or reply
to the bot by default. Disable `require_mention_in_guild` to answer all
messages in allowed channels. DMs do not require a mention.

## Configuration

Set the bot token in one of these places (earlier entries win):

1. The Bot Token secret in the plugin settings UI
2. `NAGARE_DISCORD_TOKEN` in the environment of the gateway process
3. The legacy `token` key in `config.json` in the plugin config directory

The plugin exits immediately with an explanatory message when no token is
configured.

Allowed guild, channel and user IDs are lists of strings because Discord snowflake
IDs do not fit safely in JavaScript numbers.

## Build and package

```sh
go build -o /tmp/nagare-discord .
go test ./...
```

Package it with the Nagare CLI from this directory:

```sh
nagare plugin build [--sign <private-key>]
```

It compiles the Go source to the `bin` paths declared in `metadata.json`,
signs the binary, packs the `.nagare_plugin` archive, and signs the archive
when `--sign` is given. Install the result from **Settings -> Plugin settings**
(upload, or local path on desktop).
