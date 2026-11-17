// Package protocol defines the JSON events sent over the client WebSocket.
//
// Binary frames are always raw audio (PCM16 little-endian, mono):
//   - client -> server: 16 kHz microphone audio
//   - server -> client: 24 kHz assistant speech
//
// Text frames are always one JSON Event.
package protocol

const (
	InputSampleRate  = 16000
	OutputSampleRate = 24000
)

// Server -> client event types.
const (
	SessionReady      = "session.ready"      // setup finished; start streaming mic audio
	TranscriptPartial = "transcript.partial" // live user transcript
	TranscriptFinal   = "transcript.final"   // user finished a turn
	AssistantText     = "assistant.text"     // a sentence the assistant is speaking
	AssistantDone     = "assistant.done"     // the assistant finished its reply
	ToolStarted       = "tool.started"
	ToolFinished      = "tool.finished"
	AudioStart        = "audio.start" // assistant audio for a turn begins
	AudioEnd          = "audio.end"   // all audio for a turn has been sent
	AudioClear        = "audio.clear" // stop playback now and drop buffered audio
	Error             = "error"
)

// Client -> server event types.
const (
	SessionEnd = "session.end"
	Interrupt  = "interrupt" // user tapped to stop the assistant mid-reply
)

type Event struct {
	Type       string `json:"type"`
	TurnID     int    `json:"turn_id,omitempty"`
	Text       string `json:"text,omitempty"`
	Tool       string `json:"tool,omitempty"`
	IsError    bool   `json:"is_error,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
	Message    string `json:"message,omitempty"`
}
