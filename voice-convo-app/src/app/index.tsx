import { SymbolView } from 'expo-symbols';
import { StatusBar } from 'expo-status-bar';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { MessageList } from '@/components/chat/message-list';
import { usePalette } from '@/components/chat/palette';
import { VoiceMode } from '@/components/chat/voice-mode';
import { useVoiceChat } from '@/hooks/use-voice-chat';
import { signOut } from '@/lib/firebase';

export default function ChatScreen() {
  const c = usePalette();
  const chat = useVoiceChat();
  const inVoiceMode = chat.status !== 'idle';

  const last = chat.messages[chat.messages.length - 1];
  const caption = last?.text ?? '';

  return (
    <View style={[styles.root, { backgroundColor: c.bg }]}>
      <StatusBar style="auto" />
      <SafeAreaView style={styles.root} edges={['top', 'bottom']}>
        <View style={[styles.header, { borderBottomColor: c.border }]}>
          <Pressable
            accessibilityLabel="Sign out"
            onPress={async () => {
              await chat.newChat(); // close any open voice session first
              await signOut();
            }}
            style={[styles.headerSide, { alignItems: 'flex-start' }]}
            hitSlop={10}>
            <SymbolView
              name="rectangle.portrait.and.arrow.right"
              size={20}
              tintColor={c.text}
              fallback={<Text style={{ color: c.text, fontSize: 14 }}>Sign out</Text>}
            />
          </Pressable>
          <Text style={[styles.title, { color: c.text }]}>Voice</Text>
          <Pressable accessibilityLabel="New chat" onPress={chat.newChat} style={styles.headerSide} hitSlop={10}>
            <SymbolView
              name="square.and.pencil"
              size={22}
              tintColor={c.text}
              fallback={<Text style={{ color: c.text, fontSize: 18 }}>＋</Text>}
            />
          </Pressable>
        </View>

        <MessageList messages={chat.messages} />

        {chat.error && !inVoiceMode ? (
          <Text style={[styles.error, { color: c.danger }]}>{chat.error}</Text>
        ) : null}

        <View style={styles.composerRow}>
          <Pressable
            onPress={chat.start}
            style={[styles.composer, { backgroundColor: c.bubble }]}
            accessibilityLabel="Start voice conversation">
            <Text style={[styles.placeholder, { color: c.muted }]}>Talk to the assistant</Text>
          </Pressable>
          <Pressable
            onPress={chat.start}
            accessibilityLabel="Start voice mode"
            style={({ pressed }) => [styles.voiceButton, { backgroundColor: c.button, opacity: pressed ? 0.8 : 1 }]}>
            <SymbolView
              name="waveform"
              size={22}
              tintColor={c.buttonText}
              fallback={<Text style={{ color: c.buttonText, fontSize: 18 }}>●</Text>}
            />
          </Pressable>
        </View>
      </SafeAreaView>

      {inVoiceMode ? (
        <VoiceMode
          status={chat.status}
          level={chat.level}
          caption={caption}
          error={chat.error}
          muted={chat.muted}
          onToggleMute={chat.toggleMute}
          onInterrupt={chat.interrupt}
          onEnd={chat.stop}
        />
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  header: {
    height: 52,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: 16,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  headerSide: { width: 32, alignItems: 'flex-end' },
  title: { fontSize: 17, fontWeight: '600' },
  error: { textAlign: 'center', fontSize: 14, paddingHorizontal: 16, paddingBottom: 8 },
  composerRow: { flexDirection: 'row', alignItems: 'center', gap: 10, paddingHorizontal: 12, paddingVertical: 8 },
  composer: { flex: 1, height: 48, borderRadius: 24, justifyContent: 'center', paddingHorizontal: 18 },
  placeholder: { fontSize: 16 },
  voiceButton: { width: 48, height: 48, borderRadius: 24, alignItems: 'center', justifyContent: 'center' },
});
