# Voice AI backend

Go WebSocket server for a voice assistant: Deepgram Flux (speech-to-text and turn detection), OpenAI (replies and tool use), Composio over MCP (tools), Supermemory (long-term memory), Cartesia Sonic (speech).

## Run

```sh
cp .env.example .env   # fill in keys
set -a; source .env; set +a
go run .
```

## Client protocol

Connect to `ws://HOST:8080/ws?user_id=USER_ID`, wait for `session.ready`, then stream mic audio.

- **Binary frames, client to server:** PCM16 mono 16 kHz. About 80 ms per frame (2560 bytes) works well.
- **Binary frames, server to client:** PCM16 mono 24 kHz assistant speech. Queue it and play it in order.
- **Text frames:** JSON events (`internal/protocol/events.go`). The important one is `audio.clear`: stop playback immediately and drop anything buffered.

Turn on the OS echo cancellation on the phone (iOS `.voiceChat` audio session mode, Android `VOICE_COMMUNICATION`). Without it, the mic hears the assistant and it interrupts itself.

## Layout

| Path | What it does |
|---|---|
| `main.go` | HTTP server, `/ws` and `/api/health` |
| `internal/session` | One conversation: turn-taking, WebSocket reader and writer, running replies |
| `internal/agent` | OpenAI streaming and tool loop |
| `internal/stt` | Deepgram Flux client |
| `internal/tts` | Cartesia client, one cancellable context per reply |
| `internal/tools` | Composio Tool Router session over MCP |
| `internal/memory` | Supermemory REST client |
| `internal/worker` | Background job pool for memory writes |

## Turn-taking rules (`internal/session/session.go`, `handleSTT`)

- **Flux guesses the user is done** (`EagerEndOfTurn`): start the reply early but hold speech and tools. `EndOfTurn` releases it, and `TurnResumed` throws it away.
- **User speaks again before any audio played:** cancel the reply and combine both things they said into one message.
- **User speaks while the assistant is talking:** send `audio.clear`, cancel the reply, and tell the model on the next turn roughly what the user heard.
- **A tool already ran when the user interrupted:** it finishes and stays in history, so it isn't repeated.
- Interruptions trigger on actual transcribed words, not just noise.
