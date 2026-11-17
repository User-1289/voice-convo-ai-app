import { isErrorWithCode, statusCodes } from '@react-native-google-signin/google-signin';
import { StatusBar } from 'expo-status-bar';
import { useState } from 'react';
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { usePalette } from '@/components/chat/palette';
import { signInWithGoogle } from '@/lib/firebase';

export default function SignInScreen() {
  const c = usePalette();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onPress = async () => {
    setBusy(true);
    setError(null);
    try {
      await signInWithGoogle(); // on success the layout swaps to the chat screen
    } catch (e) {
      if (isErrorWithCode(e) && e.code === statusCodes.IN_PROGRESS) return;
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={[styles.root, { backgroundColor: c.bg }]}>
      <StatusBar style="auto" />
      <SafeAreaView style={styles.content} edges={['top', 'bottom']}>
        <View style={styles.hero}>
          <Text style={[styles.title, { color: c.text }]}>Voice</Text>
          <Text style={[styles.subtitle, { color: c.muted }]}>
            Sign in so the assistant remembers you across conversations.
          </Text>
        </View>

        {error ? <Text style={[styles.error, { color: c.danger }]}>{error}</Text> : null}

        <Pressable
          onPress={onPress}
          disabled={busy}
          accessibilityRole="button"
          accessibilityLabel="Continue with Google"
          style={({ pressed }) => [styles.button, { backgroundColor: c.button, opacity: pressed || busy ? 0.8 : 1 }]}>
          {busy ? (
            <ActivityIndicator color={c.buttonText} />
          ) : (
            <Text style={[styles.buttonText, { color: c.buttonText }]}>Continue with Google</Text>
          )}
        </Pressable>
      </SafeAreaView>
    </View>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  content: { flex: 1, paddingHorizontal: 24, justifyContent: 'space-between' },
  hero: { flex: 1, justifyContent: 'center', alignItems: 'center', gap: 12 },
  title: { fontSize: 34, fontWeight: '700' },
  subtitle: { fontSize: 16, textAlign: 'center', maxWidth: 300 },
  error: { textAlign: 'center', fontSize: 14, marginBottom: 12 },
  button: { height: 52, borderRadius: 26, alignItems: 'center', justifyContent: 'center', marginBottom: 16 },
  buttonText: { fontSize: 17, fontWeight: '600' },
});
