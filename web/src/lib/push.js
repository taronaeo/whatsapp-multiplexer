// Web Push: this device's notification subscription.
import { wamFetchPushKey, wamSavePush, wamDeletePush } from './api.js';

export const wamPushSupported = () =>
  'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;

async function wamCurrent() {
  // Never resolves without a service worker (the dev server has none).
  if (!(await navigator.serviceWorker.getRegistration())) return null;
  return (await navigator.serviceWorker.ready).pushManager.getSubscription();
}

export async function wamPushIsOn() {
  return wamPushSupported() && Notification.permission === 'granted' && !!(await wamCurrent());
}

// Must be called straight from a tap: iOS only asks for permission then.
export async function wamPushEnable() {
  if ((await Notification.requestPermission()) !== 'granted') {
    throw new Error('Notifications are blocked. Allow them for this app in your device settings.');
  }
  const { key } = await wamFetchPushKey();
  const reg = await navigator.serviceWorker.ready;
  const raw = atob(key.replace(/-/g, '+').replace(/_/g, '/'));
  const sub = await reg.pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: Uint8Array.from(raw, (c) => c.charCodeAt(0)),
  });
  await wamSavePush(sub.toJSON());
}

export async function wamPushDisable() {
  const sub = await wamCurrent();
  if (!sub) return;
  await wamDeletePush(sub.endpoint);
  await sub.unsubscribe();
}

// After signing in again, tie the existing subscription to the new session.
export async function wamPushResume() {
  if (await wamPushIsOn()) await wamSavePush((await wamCurrent()).toJSON());
}
