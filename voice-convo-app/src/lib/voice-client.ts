// VoiceClient streams microphone audio to the Go voice server over a
// WebSocket and plays the assistant's speech as it arrives.
//
// Wire format (see backend/internal/protocol/events.go):
//   binary frames, app -> server: PCM16 mono 16 kHz
//   binary frames, server -> app: PCM16 mono 24 kHz
//   text frames: JSON events
import {
  AudioBufferQueueSourceNode,
  AudioContext,
  AudioManager,
  AudioRecorder,
} from 'react-native-audio-api';

const INPUT_RATE = 16000;
const OUTPUT_RATE = 24000;
const FRAME_SAMPLES = 1280; // 80 ms at 16 kHz
// Keep the mic closed this long after the assistant stops, so the tail of its
// own voice (room echo) isn't sent back as if the user said it.
const ECHO_TAIL_MS = 400;

export type ServerEvent = {
  type: string;
  turn_id?: number;
  text?: string;
  tool?: string;
  is_error?: boolean;
  message?: string;
};

type Handlers = {
  onEvent: (ev: ServerEvent) => void;
  onPlaybackIdle: () => void; // all assistant audio has finished playing
  onLevel: (level: number) => void; // 0..1, mic or speaker loudness
  onClose: (reason: string) => void;
};

export class VoiceClient {
  private ws: WebSocket | null = null;
  private recorder: AudioRecorder | null = null;
  private ctx: AudioContext | null = null;
  private queue: AudioBufferQueueSourceNode | null = null;
  private queueStarted = false;
  private serverDoneSending = false;
  private pendingBuffers = 0;
  private leftover: Uint8Array | null = null;
  private muted = false;
  private assistantSpeaking = false; // from the first audio chunk until playback ends
  private micOpenAt = 0;
  private closed = false;

  constructor(private handlers: Handlers) {}

  async start(url: string) {
    const permission = await AudioManager.requestRecordingPermissions();
    if (permission !== 'Granted') {
      throw new Error('Microphone permission is needed to talk.');
    }

    // Record and play at the same time with the phone's echo cancellation on,
    // so the assistant doesn't hear itself and interrupt.
    AudioManager.setSystemOptions({
      ios: {
        category: 'playAndRecord',
        mode: 'voiceChat',
        options: ['defaultToSpeaker', 'allowBluetoothHFP'],
      },
      android: { mode: 'inCommunication' },
    });
    await AudioManager.setAudioSessionActivity(true);

    this.ctx = new AudioContext({ androidOutputProfile: 'voiceCommunication' });

    await this.openSocket(url);
    await this.startMic();
  }

  setMuted(muted: boolean) {
    this.muted = muted;
  }

  /** Stop the assistant mid-reply (tap to interrupt). */
  interrupt() {
    if (!this.assistantSpeaking) return;
    try {
      this.ws?.send(JSON.stringify({ type: 'interrupt' }));
    } catch {}
    this.clearPlayback();
    this.handlers.onPlaybackIdle();
  }

  async stop() {
    if (this.closed) return;
    this.closed = true;
    try {
      this.ws?.send(JSON.stringify({ type: 'session.end' }));
    } catch {}
    this.ws?.close();
    this.ws = null;
    this.recorder?.clearOnAudioReady();
    await this.recorder?.stop().catch(() => {});
    this.recorder = null;
    this.clearPlayback();
    await this.ctx?.close().catch(() => {});
    this.ctx = null;
    await AudioManager.setAudioSessionActivity(false).catch(() => {});
  }

  private openSocket(url: string) {
    return new Promise<void>((resolve, reject) => {
      const ws = new WebSocket(url);
      ws.binaryType = 'arraybuffer';
      this.ws = ws;
      let ready = false;

      const timer = setTimeout(() => {
        if (!ready) reject(new Error("Couldn't reach the voice server."));
      }, 15000);

      ws.onmessage = (msg) => {
        if (typeof msg.data !== 'string') {
          this.playChunk(msg.data as ArrayBuffer);
          return;
        }
        let ev: ServerEvent;
        try {
          ev = JSON.parse(msg.data);
        } catch {
          return;
        }
        if (ev.type === 'session.ready' && !ready) {
          ready = true;
          clearTimeout(timer);
          resolve();
        }
        this.handleControl(ev);
        this.handlers.onEvent(ev);
      };
      ws.onerror = () => {
        if (!ready) {
          clearTimeout(timer);
          reject(new Error("Couldn't reach the voice server."));
        }
      };
      ws.onclose = (e) => {
        clearTimeout(timer);
        if (!ready) {
          reject(new Error('The voice server closed the connection during setup.'));
          return;
        }
        if (!this.closed) this.handlers.onClose(e.reason || 'connection closed');
      };
    });
  }

  private async startMic() {
    const recorder = new AudioRecorder({
      iosVoiceProcessing: true,
      androidInputPreset: 'voiceCommunication',
    });
    this.recorder = recorder;

    recorder.onAudioReady(
      { sampleRate: INPUT_RATE, bufferLength: FRAME_SAMPLES, channelCount: 1 },
      ({ buffer }) => {
        const ws = this.ws;
        if (!ws || ws.readyState !== WebSocket.OPEN) return;
        let samples = buffer.getChannelData(0);
        if (buffer.sampleRate !== INPUT_RATE) {
          samples = resample(samples, buffer.sampleRate, INPUT_RATE);
        }
        // While the assistant is talking, the mic would hear the speaker and the
        // assistant would answer itself. Send silence instead (keeps the stream alive).
        const echoGuard = this.assistantSpeaking || Date.now() < this.micOpenAt;
        if (this.muted || echoGuard) {
          samples = new Float32Array(samples.length);
        } else {
          this.handlers.onLevel(rms(samples));
        }
        ws.send(floatToPcm16(samples));
      },
    );
    recorder.onError((e) => console.warn('recorder error', e));

    const result = await recorder.start();
    if (result.status !== 'success') {
      throw new Error("Couldn't start the microphone.");
    }
  }

  private handleControl(ev: ServerEvent) {
    switch (ev.type) {
      case 'audio.start':
        this.serverDoneSending = false;
        break;
      case 'audio.end':
        this.serverDoneSending = true;
        if (this.pendingBuffers === 0) this.finishPlayback();
        break;
      case 'audio.clear':
        this.clearPlayback();
        this.handlers.onPlaybackIdle();
        break;
    }
  }

  private isPlaying() {
    return this.pendingBuffers > 0;
  }

  private playChunk(data: ArrayBuffer) {
    const ctx = this.ctx;
    if (!ctx) return;

    // Keep 16-bit samples aligned if a chunk ends on an odd byte.
    let bytes = new Uint8Array(data);
    if (this.leftover) {
      const joined = new Uint8Array(this.leftover.length + bytes.length);
      joined.set(this.leftover);
      joined.set(bytes, this.leftover.length);
      bytes = joined;
      this.leftover = null;
    }
    if (bytes.length % 2 === 1) {
      this.leftover = bytes.slice(bytes.length - 1);
      bytes = bytes.slice(0, bytes.length - 1);
    }
    if (bytes.length === 0) return;

    const pcm = new Int16Array(bytes.buffer, bytes.byteOffset, bytes.length / 2);
    const floats = new Float32Array(pcm.length);
    for (let i = 0; i < pcm.length; i++) floats[i] = pcm[i] / 32768;

    // Play at the context's own rate. A buffer whose rate doesn't match the
    // output can play back too fast (chipmunk voice), so resample here.
    const rate = ctx.sampleRate;
    const samples = rate === OUTPUT_RATE ? floats : resample(floats, OUTPUT_RATE, rate);
    const buf = ctx.createBuffer(1, samples.length, rate);
    buf.copyToChannel(samples, 0);

    if (!this.queue) {
      const queue = ctx.createBufferQueueSource();
      queue.connect(ctx.destination);
      queue.onbufferended = () => {
        this.pendingBuffers = Math.max(0, this.pendingBuffers - 1);
        if (this.pendingBuffers === 0 && this.serverDoneSending) this.finishPlayback();
      };
      this.queue = queue;
      this.queueStarted = false;
    }
    this.queue.enqueueBuffer(buf);
    this.pendingBuffers++;
    this.assistantSpeaking = true;
    if (!this.queueStarted) {
      this.queue.start(ctx.currentTime + 0.05);
      this.queueStarted = true;
    }
    this.handlers.onLevel(rms(samples) * 1.5);
  }

  private finishPlayback() {
    this.resetQueue();
    this.handlers.onPlaybackIdle();
  }

  private clearPlayback() {
    this.queue?.clearBuffers();
    this.resetQueue();
  }

  private resetQueue() {
    if (this.queue) {
      this.queue.onbufferended = null;
      try {
        this.queue.stop();
      } catch {}
      this.queue.disconnect();
    }
    if (this.assistantSpeaking) this.micOpenAt = Date.now() + ECHO_TAIL_MS;
    this.assistantSpeaking = false;
    this.queue = null;
    this.queueStarted = false;
    this.pendingBuffers = 0;
    this.serverDoneSending = false;
    this.leftover = null;
  }
}

function floatToPcm16(samples: Float32Array): ArrayBuffer {
  const out = new Int16Array(samples.length);
  for (let i = 0; i < samples.length; i++) {
    const s = Math.max(-1, Math.min(1, samples[i]));
    out[i] = s < 0 ? s * 0x8000 : s * 0x7fff;
  }
  return out.buffer;
}

function resample(input: Float32Array, from: number, to: number): Float32Array<ArrayBuffer> {
  const ratio = from / to;
  const out = new Float32Array(Math.floor(input.length / ratio));
  for (let i = 0; i < out.length; i++) {
    const pos = i * ratio;
    const j = Math.floor(pos);
    const frac = pos - j;
    const a = input[j] ?? 0;
    const b = input[j + 1] ?? a;
    out[i] = a + (b - a) * frac;
  }
  return out;
}

function rms(samples: Float32Array): number {
  if (samples.length === 0) return 0;
  let sum = 0;
  for (let i = 0; i < samples.length; i++) sum += samples[i] * samples[i];
  return Math.min(1, Math.sqrt(sum / samples.length) * 4);
}
