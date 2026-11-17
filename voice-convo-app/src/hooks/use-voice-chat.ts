import { useCallback, useEffect, useRef, useState } from 'react';
import { useSharedValue, withTiming } from 'react-native-reanimated';

import { getIdToken } from '@/lib/firebase';
import { ServerEvent, VoiceClient } from '@/lib/voice-client';

export type ChatMessage = {
  id: string;
  role: 'user' | 'assistant';
  text: string;
  live?: boolean; // user is still speaking
  tools?: string[];
  interrupted?: boolean;
};

export type VoiceStatus = 'idle' | 'connecting' | 'listening' | 'thinking' | 'speaking' | 'error';

const SERVER_URL = process.env.EXPO_PUBLIC_SERVER_URL ?? 'ws://localhost:8080';

let nextId = 0;
const newId = () => String(++nextId);

export function useVoiceChat() {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [status, setStatus] = useState<VoiceStatus>('idle');
  const [error, setError] = useState<string | null>(null);
  const [muted, setMuted] = useState(false);
  const level = useSharedValue(0);

  const client = useRef<VoiceClient | null>(null);
  const liveUserId = useRef<string | null>(null);
  const assistantIds = useRef(new Map<number, string>());

  const upsertAssistant = useCallback((turnId: number, update: (m: ChatMessage) => ChatMessage) => {
    setMessages((prev) => {
      let id = assistantIds.current.get(turnId);
      if (!id) {
        id = newId();
        assistantIds.current.set(turnId, id);
        return [...prev, update({ id, role: 'assistant', text: '' })];
      }
      return prev.map((m) => (m.id === id ? update(m) : m));
    });
  }, []);

  const onEvent = useCallback(
    (ev: ServerEvent) => {
      switch (ev.type) {
        case 'session.ready':
          setStatus('listening');
          break;
        case 'transcript.partial': {
          const text = ev.text ?? '';
          setStatus('listening');
          setMessages((prev) => {
            const id = liveUserId.current;
            if (id && prev.some((m) => m.id === id)) {
              return prev.map((m) => (m.id === id ? { ...m, text } : m));
            }
            const nid = newId();
            liveUserId.current = nid;
            return [...prev, { id: nid, role: 'user', text, live: true }];
          });
          break;
        }
        case 'transcript.final': {
          const text = ev.text ?? '';
          const id = liveUserId.current;
          liveUserId.current = null;
          setMessages((prev) =>
            id && prev.some((m) => m.id === id)
              ? prev.map((m) => (m.id === id ? { ...m, text, live: false } : m))
              : [...prev, { id: newId(), role: 'user', text }],
          );
          setStatus('thinking');
          break;
        }
        case 'assistant.text':
          if (ev.turn_id == null) break;
          upsertAssistant(ev.turn_id, (m) => ({
            ...m,
            text: m.text ? `${m.text} ${ev.text ?? ''}` : (ev.text ?? ''),
          }));
          break;
        case 'tool.started':
          if (ev.turn_id == null || !ev.tool) break;
          setStatus('thinking');
          upsertAssistant(ev.turn_id, (m) => ({ ...m, tools: [...(m.tools ?? []), ev.tool!] }));
          break;
        case 'audio.start':
          setStatus('speaking');
          break;
        case 'audio.clear':
          if (ev.turn_id != null && assistantIds.current.has(ev.turn_id)) {
            upsertAssistant(ev.turn_id, (m) => ({ ...m, interrupted: true }));
          }
          setStatus('listening');
          break;
        case 'error':
          setError(ev.message ?? 'Something went wrong');
          break;
      }
    },
    [upsertAssistant],
  );

  const start = useCallback(async () => {
    if (client.current) return;
    setError(null);
    setMuted(false);
    setStatus('connecting');
    assistantIds.current.clear(); // turn ids restart for every connection
    const c = new VoiceClient({
      onEvent,
      onPlaybackIdle: () => setStatus((s) => (s === 'speaking' ? 'listening' : s)),
      onLevel: (l) => {
        level.set(withTiming(l, { duration: 90 }));
      },
      onClose: (reason) => {
        client.current = null;
        setStatus('error');
        setError((prev) => prev ?? `Disconnected: ${reason}`); // keep the server's own error if it sent one
      },
    });
    client.current = c;
    try {
      // The server verifies this Firebase ID token and uses its uid as the user
      // ID, so memory and connected accounts follow the user across conversations.
      const token = await getIdToken();
      await c.start(`${SERVER_URL}/ws?token=${encodeURIComponent(token)}`);
    } catch (e) {
      client.current = null;
      await c.stop();
      setStatus('error');
      const msg = e instanceof Error ? e.message : String(e);
      setError((prev) => prev ?? msg); // prefer the server's error event if one arrived
    }
  }, [onEvent, level]);

  const stop = useCallback(async () => {
    const c = client.current;
    client.current = null;
    liveUserId.current = null;
    setStatus('idle');
    level.set(withTiming(0));
    await c?.stop();
  }, [level]);

  const interrupt = useCallback(() => {
    client.current?.interrupt();
  }, []);

  const toggleMute = useCallback(() => {
    setMuted((m) => {
      client.current?.setMuted(!m);
      return !m;
    });
  }, []);

  const newChat = useCallback(async () => {
    await stop();
    assistantIds.current.clear();
    setMessages([]);
    setError(null);
  }, [stop]);

  useEffect(() => {
    return () => {
      client.current?.stop();
    };
  }, []);

  return { messages, status, error, muted, level, start, stop, interrupt, toggleMute, newChat };
}
