import { SymbolView } from 'expo-symbols';
import { useEffect } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import Animated, {
  Easing,
  SharedValue,
  useAnimatedStyle,
  useSharedValue,
  withRepeat,
  withTiming,
} from 'react-native-reanimated';
import { SafeAreaView } from 'react-native-safe-area-context';

import type { VoiceStatus } from '@/hooks/use-voice-chat';
import { usePalette } from './palette';

const STATUS_LABEL: Record<VoiceStatus, string> = {
  idle: '',
  connecting: 'Connecting…',
  listening: 'Listening',
  thinking: 'Thinking…',
  speaking: 'Tap to interrupt',
  error: '',
};

type Props = {
  status: VoiceStatus;
  level: SharedValue<number>;
  caption: string;
  error: string | null;
  muted: boolean;
  onToggleMute: () => void;
  onInterrupt: () => void;
  onEnd: () => void;
};

export function VoiceMode({ status, level, caption, error, muted, onToggleMute, onInterrupt, onEnd }: Props) {
  const c = usePalette();

  return (
    <View style={[StyleSheet.absoluteFill, { backgroundColor: c.bg }]}>
      <SafeAreaView style={styles.safe}>
        <Pressable
          style={styles.center}
          onPress={onInterrupt}
          disabled={status !== 'speaking'}
          accessibilityLabel="Tap to interrupt">
          <Orb level={level} status={status} />
        </Pressable>

        <View style={styles.captionArea}>
          {error ? (
            <Text style={[styles.error, { color: c.danger }]}>{error}</Text>
          ) : (
            <>
              <Text style={[styles.status, { color: c.muted }]}>{muted ? 'Muted' : STATUS_LABEL[status]}</Text>
              <Text numberOfLines={3} style={[styles.caption, { color: c.text }]}>
                {caption}
              </Text>
            </>
          )}
        </View>

        <View style={styles.controls}>
          <RoundButton
            label={muted ? 'Unmute' : 'Mute'}
            onPress={onToggleMute}
            bg={muted ? c.danger : c.bubble}
            icon={muted ? 'mic.slash.fill' : 'mic.fill'}
            fallback={muted ? '🔇' : '🎙'}
            tint={muted ? '#FFFFFF' : c.text}
          />
          <RoundButton label="End" onPress={onEnd} bg={c.bubble} icon="xmark" fallback="✕" tint={c.text} />
        </View>
      </SafeAreaView>
    </View>
  );
}

function Orb({ level, status }: { level: SharedValue<number>; status: VoiceStatus }) {
  const c = usePalette();
  const breathe = useSharedValue(0);

  useEffect(() => {
    breathe.value = withRepeat(withTiming(1, { duration: 1800, easing: Easing.inOut(Easing.sin) }), -1, true);
  }, [breathe]);

  const thinking = status === 'thinking' || status === 'connecting';

  const outer = useAnimatedStyle(() => ({
    transform: [{ scale: 1 + breathe.value * 0.04 + level.value * 0.35 }],
    opacity: 0.55 + level.value * 0.3,
  }));
  const mid = useAnimatedStyle(() => ({
    transform: [{ scale: 1 + level.value * 0.22 + (thinking ? breathe.value * 0.08 : 0) }],
  }));
  const core = useAnimatedStyle(() => ({
    transform: [{ scale: 1 + level.value * 0.12 }],
  }));

  return (
    <View style={styles.orbBox}>
      <Animated.View style={[styles.orb, styles.orbOuter, { backgroundColor: c.orbOuter }, outer]} />
      <Animated.View style={[styles.orb, styles.orbMid, { backgroundColor: c.orbMid }, mid]} />
      <Animated.View style={[styles.orb, styles.orbCore, { backgroundColor: c.orbCore }, core]} />
    </View>
  );
}

function RoundButton(props: {
  label: string;
  onPress: () => void;
  bg: string;
  icon: 'mic.fill' | 'mic.slash.fill' | 'xmark';
  fallback: string;
  tint: string;
}) {
  return (
    <Pressable
      accessibilityLabel={props.label}
      onPress={props.onPress}
      style={({ pressed }) => [styles.round, { backgroundColor: props.bg, opacity: pressed ? 0.7 : 1 }]}>
      <SymbolView
        name={props.icon}
        size={24}
        tintColor={props.tint}
        fallback={<Text style={{ fontSize: 22, color: props.tint }}>{props.fallback}</Text>}
      />
    </Pressable>
  );
}

const ORB = 220;

const styles = StyleSheet.create({
  safe: { flex: 1 },
  center: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  orbBox: { width: ORB * 1.4, height: ORB * 1.4, alignItems: 'center', justifyContent: 'center' },
  orb: { position: 'absolute', borderRadius: 999 },
  orbOuter: { width: ORB, height: ORB },
  orbMid: { width: ORB * 0.78, height: ORB * 0.78, opacity: 0.85 },
  orbCore: { width: ORB * 0.56, height: ORB * 0.56 },
  captionArea: { minHeight: 110, paddingHorizontal: 32, alignItems: 'center', gap: 8 },
  status: { fontSize: 14, letterSpacing: 0.3 },
  caption: { fontSize: 18, lineHeight: 26, textAlign: 'center' },
  error: { fontSize: 15, textAlign: 'center' },
  controls: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    paddingHorizontal: 40,
    paddingBottom: 24,
  },
  round: { width: 64, height: 64, borderRadius: 32, alignItems: 'center', justifyContent: 'center' },
});
