// Firebase Auth with Google Sign-In.
//
// The native Google Sign-In sheet gives us a Google ID token, which we swap for
// a Firebase session. The Firebase user's uid is the app's user ID everywhere
// (memory, tools), and the server verifies it from the Firebase ID token.
import AsyncStorage from '@react-native-async-storage/async-storage';
import { GoogleSignin, isSuccessResponse } from '@react-native-google-signin/google-signin';
import { getApp, getApps, initializeApp } from 'firebase/app';
import * as FirebaseAuth from 'firebase/auth';
import { Auth, GoogleAuthProvider, signInWithCredential } from 'firebase/auth';

const firebaseConfig = {
  apiKey: process.env.EXPO_PUBLIC_FIREBASE_API_KEY,
  authDomain: process.env.EXPO_PUBLIC_FIREBASE_AUTH_DOMAIN,
  projectId: process.env.EXPO_PUBLIC_FIREBASE_PROJECT_ID,
  appId: process.env.EXPO_PUBLIC_FIREBASE_APP_ID,
};

const app = getApps().length ? getApp() : initializeApp(firebaseConfig);

// getReactNativePersistence is only in the React Native build of firebase/auth
// (Metro picks it), and isn't in the public TypeScript types.
const getReactNativePersistence = (
  FirebaseAuth as unknown as {
    getReactNativePersistence: (storage: typeof AsyncStorage) => FirebaseAuth.Persistence;
  }
).getReactNativePersistence;

function createAuth(): Auth {
  try {
    // Keeps the user signed in across app restarts.
    return FirebaseAuth.initializeAuth(app, { persistence: getReactNativePersistence(AsyncStorage) });
  } catch {
    // Already initialized (e.g. after a fast refresh).
    return FirebaseAuth.getAuth(app);
  }
}

export const auth = createAuth();

GoogleSignin.configure({
  // The "Web client" OAuth ID from Firebase/Google Cloud. Required to get an idToken.
  webClientId: process.env.EXPO_PUBLIC_GOOGLE_WEB_CLIENT_ID,
  iosClientId: process.env.EXPO_PUBLIC_GOOGLE_IOS_CLIENT_ID,
});

/** Shows the Google account picker and signs into Firebase. Returns false if cancelled. */
export async function signInWithGoogle(): Promise<boolean> {
  await GoogleSignin.hasPlayServices({ showPlayServicesUpdateDialog: true });
  const res = await GoogleSignin.signIn();
  if (!isSuccessResponse(res)) return false;
  const idToken = res.data.idToken;
  if (!idToken) {
    throw new Error('Google did not return an ID token. Check EXPO_PUBLIC_GOOGLE_WEB_CLIENT_ID.');
  }
  await signInWithCredential(auth, GoogleAuthProvider.credential(idToken));
  return true;
}

export async function signOut() {
  await GoogleSignin.signOut().catch(() => {});
  await auth.signOut();
}

/** A fresh Firebase ID token for the server (refreshed automatically when near expiry). */
export async function getIdToken(): Promise<string> {
  const user = auth.currentUser;
  if (!user) throw new Error('You need to sign in first.');
  return user.getIdToken();
}
