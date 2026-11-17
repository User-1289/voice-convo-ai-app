import { useEffect, useRef } from 'react';
import { FlatList, StyleSheet, Text, View } from 'react-native';

import type { ChatMessage } from '@/hooks/use-voice-chat';
import { usePalette } from './palette';

export function MessageList({ messages }: { messages: ChatMessage[] }) {
  const c = usePalette();
  const list = useRef<FlatList<ChatMessage>>(null);

  useEffect(() => {
    if (messages.length) requestAnimationFrame(() => list.current?.scrollToEnd({ animated: true }));
  }, [messages]);

  if (messages.length === 0) {
    return (
      <View style={styles.empty}>
        <Text style={[styles.emptyTitle, { color: c.text }]}>What&apos;s on your mind?</Text>
        <Text style={[styles.emptyHint, { color: c.muted }]}>Tap the voice button and start talking.</Text>
      </View>
    );
  }

  return (
    <FlatList
      ref={list}
      data={messages}
      keyExtractor={(m) => m.id}
      contentContainerStyle={styles.content}
      renderItem={({ item }) =>
        item.role === 'user' ? (
          <View style={[styles.userBubble, { backgroundColor: c.bubble }]}>
            <Text style={[styles.body, { color: item.live ? c.muted : c.text }]}>{item.text}</Text>
          </View>
        ) : (
          <View style={styles.assistant}>
            {item.tools?.map((tool, i) => (
              <Text key={`${tool}-${i}`} style={[styles.tool, { color: c.muted, borderColor: c.border }]}>
                Used {prettyTool(tool)}
              </Text>
            ))}
            {item.text ? <Text style={[styles.body, { color: c.text }]}>{item.text}</Text> : null}
            {item.interrupted ? <Text style={[styles.note, { color: c.muted }]}>Interrupted</Text> : null}
          </View>
        )
      }
    />
  );
}

function prettyTool(name: string) {
  return name.toLowerCase().replace(/^composio_/, '').replace(/_/g, ' ');
}

const styles = StyleSheet.create({
  empty: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: 8, paddingHorizontal: 32 },
  emptyTitle: { fontSize: 26, fontWeight: '600', textAlign: 'center' },
  emptyHint: { fontSize: 15, textAlign: 'center' },
  content: { paddingHorizontal: 16, paddingVertical: 20, gap: 20 },
  userBubble: {
    alignSelf: 'flex-end',
    maxWidth: '80%',
    borderRadius: 22,
    paddingHorizontal: 16,
    paddingVertical: 10,
  },
  assistant: { alignSelf: 'stretch', gap: 8 },
  body: { fontSize: 16, lineHeight: 24 },
  tool: {
    alignSelf: 'flex-start',
    fontSize: 13,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: 12,
    paddingHorizontal: 10,
    paddingVertical: 4,
    overflow: 'hidden',
  },
  note: { fontSize: 13, fontStyle: 'italic' },
});
