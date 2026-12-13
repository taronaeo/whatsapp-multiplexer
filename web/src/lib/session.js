import { wamLogout } from './api.js';
import { wamCloseSocket } from './socket.js';

export async function wamSignOut() {
  wamCloseSocket();
  await wamLogout().catch(() => {});
  location.href = '/';
}
