// Package config reads server settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	Port string

	OpenAIKey             string
	OpenAIModel           string
	OpenAIReasoningEffort string // optional: minimal | low | medium | high (reasoning models only)

	DeepgramKey      string
	DeepgramEagerEOT string // optional, e.g. "0.5"; enables speculative replies

	CartesiaKey     string
	CartesiaVoiceID string
	CartesiaModel   string
	CartesiaVersion string

	SupermemoryKey string // optional; memory is off without it

	// FirebaseProjectID turns on sign-in: clients must send a Firebase ID token
	// and its uid becomes the user ID. Without it, clients pass user_id directly (dev only).
	FirebaseProjectID string

	ComposioKey      string   // optional; tools are off without it
	ComposioToolkits []string // optional allowlist, e.g. gmail,googlecalendar
}

func Load() (Config, error) {
	c := Config{
		Port:                  env("PORT", "8080"),
		OpenAIKey:             os.Getenv("OPENAI_API_KEY"),
		OpenAIModel:           env("OPENAI_MODEL", "gpt-5.4-mini"),
		OpenAIReasoningEffort: os.Getenv("OPENAI_REASONING_EFFORT"),
		DeepgramKey:           os.Getenv("DEEPGRAM_API_KEY"),
		DeepgramEagerEOT:      os.Getenv("DEEPGRAM_EAGER_EOT"),
		CartesiaKey:           os.Getenv("CARTESIA_API_KEY"),
		CartesiaVoiceID:       os.Getenv("CARTESIA_VOICE_ID"),
		CartesiaModel:         env("CARTESIA_MODEL", "sonic-latest"),
		CartesiaVersion:       env("CARTESIA_VERSION", "2026-08-14"),
		SupermemoryKey:        os.Getenv("SUPERMEMORY_API_KEY"),
		FirebaseProjectID:     os.Getenv("FIREBASE_PROJECT_ID"),
		ComposioKey:           os.Getenv("COMPOSIO_API_KEY"),
	}
	if t := os.Getenv("COMPOSIO_TOOLKITS"); t != "" {
		for _, s := range strings.Split(t, ",") {
			if s = strings.TrimSpace(s); s != "" {
				c.ComposioToolkits = append(c.ComposioToolkits, s)
			}
		}
	}

	var missing []string
	for name, v := range map[string]string{
		"OPENAI_API_KEY":    c.OpenAIKey,
		"DEEPGRAM_API_KEY":  c.DeepgramKey,
		"CARTESIA_API_KEY":  c.CartesiaKey,
		"CARTESIA_VOICE_ID": c.CartesiaVoiceID,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("missing required env vars: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
