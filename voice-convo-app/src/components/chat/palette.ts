import { useColorScheme } from 'react-native';

const light = {
  bg: '#FFFFFF',
  text: '#0D0D0D',
  muted: '#8E8E8E',
  bubble: '#F2F2F3',
  border: '#E6E6E8',
  button: '#0D0D0D',
  buttonText: '#FFFFFF',
  orbOuter: '#CFE2FF',
  orbMid: '#8DB8FF',
  orbCore: '#3D7BF0',
  danger: '#D93F3F',
};

const dark: typeof light = {
  bg: '#1F1F21',
  text: '#ECECEE',
  muted: '#9A9AA0',
  bubble: '#2F2F33',
  border: '#38383D',
  button: '#ECECEE',
  buttonText: '#0D0D0D',
  orbOuter: '#1F3B6B',
  orbMid: '#3566C4',
  orbCore: '#7BA9FF',
  danger: '#FF7A7A',
};

export type Palette = typeof light;

export function usePalette(): Palette {
  return useColorScheme() === 'dark' ? dark : light;
}
