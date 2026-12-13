// One WebSocket per tab with exponential-backoff reconnect. After reconnecting
// we resync chats and the open conversation, since events may have been missed.
import { wamState, wamApplyEvent } from './state.svelte.js';

let ws;
let attempt = 0;
let stopped = false;
let everConnected = false;

export function wamConnectSocket() {
  stopped = false;
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  ws = new WebSocket(`${proto}//${location.host}/ws`);
  ws.onopen = () => {
    wamState.connected = true;
    if (everConnected) wamApplyEvent({ type: 'chats.resync' });
    everConnected = true;
    attempt = 0;
  };
  ws.onmessage = (e) => {
    try {
      wamApplyEvent(JSON.parse(e.data));
    } catch (err) {
      console.error('bad event', err);
    }
  };
  ws.onclose = () => {
    wamState.connected = false;
    if (stopped) return;
    const delay = Math.min(30000, 500 * 2 ** attempt++) + Math.random() * 500;
    setTimeout(wamConnectSocket, delay);
  };
}

export function wamCloseSocket() {
  stopped = true;
  ws?.close();
}
