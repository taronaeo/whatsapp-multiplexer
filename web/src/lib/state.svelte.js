// Global app state (Svelte 5 runes) and the reducers that apply server events to it.
import { toast } from 'svelte-sonner';
import { wamFetchChats, wamFetchContacts, wamFetchLists, wamFetchPhoneContacts, wamFetchMessages, wamFetchWAProfile, wamMarkRead } from './api.js';

export const wamState = $state({
  hooksVersion: 0, // bumped when an admin switches a hook
  scheduledVersion: {}, // chat jid -> bumped when its scheduled messages change
  me: null,
  config: null,
  chats: [],
  lists: [],
  contacts: [], // organisation address book, sorted by name
  contactsByJid: {}, // jid -> contact
  phoneContacts: [], // saved in the linked phone's address book (read-only)
  activeJid: null,
  messages: {}, // jid -> array (oldest first)
  hasMore: {}, // jid -> bool
  waStatus: null,
  waProfile: null, // linked account's name, number, about text and photo id
  view: 'chats', // 'calls' | 'chats' | 'contacts' | 'settings' | 'audit'
  callsVersion: 0, // bumped when a call is noted
  connected: false,
});

function wamSortChats() {
  wamState.chats.sort((a, b) => !!b.pinned - !!a.pinned || new Date(b.last_msg_at) - new Date(a.last_msg_at));
}

export function wamUpsertChat(chat) {
  const i = wamState.chats.findIndex((c) => c.jid === chat.jid);
  if (chat.jid === wamState.activeJid && document.hasFocus()) chat.unread = 0;
  if (i >= 0) wamState.chats[i] = chat;
  else wamState.chats.push(chat);
  wamSortChats();
}

export async function wamLoadChats() {
  wamState.chats = await wamFetchChats();
}

export async function wamLoadProfile() {
  wamState.waProfile = await wamFetchWAProfile();
}

export async function wamLoadPhoneContacts() {
  wamState.phoneContacts = await wamFetchPhoneContacts();
}

export async function wamLoadLists() {
  wamState.lists = await wamFetchLists();
}

export async function wamLoadContacts() {
  const list = await wamFetchContacts();
  wamState.contacts = list;
  wamState.contactsByJid = Object.fromEntries(list.map((c) => [c.jid, c]));
}

// wamMessageContact switches to the conversation with a contact, even if no chat exists yet.
export function wamMessageContact(jid) {
  wamState.view = 'chats';
  wamOpenChat(jid).catch((e) => wamAlert(e.message, 'error'));
}

export async function wamOpenChat(jid) {
  wamState.activeJid = jid;
  if (!wamState.messages[jid]) {
    const msgs = await wamFetchMessages(jid);
    wamState.messages[jid] = msgs;
    wamState.hasMore[jid] = msgs.length === 50;
  }
  wamMarkActiveRead();
}

export async function wamLoadOlder(jid) {
  const list = wamState.messages[jid];
  if (!list?.length || !wamState.hasMore[jid]) return 0;
  const before = new Date(list[0].timestamp).getTime();
  const older = await wamFetchMessages(jid, before);
  const ids = new Set(list.map((m) => m.id));
  wamState.messages[jid] = [...older.filter((m) => !ids.has(m.id)), ...list];
  wamState.hasMore[jid] = older.length === 50;
  return older.length;
}

let readTimer;
export function wamMarkActiveRead() {
  const jid = wamState.activeJid;
  const chat = wamState.chats.find((c) => c.jid === jid);
  if (!jid || !chat || chat.unread === 0) return;
  chat.unread = 0;
  clearTimeout(readTimer);
  readTimer = setTimeout(() => wamMarkRead(jid).catch(() => {}), 300);
}

function wamFindMsg(jid, id) {
  return wamState.messages[jid]?.find((m) => m.id === id);
}

export function wamAddMessage(m) {
  const list = wamState.messages[m.chat_jid];
  if (!list) return;
  const existing = list.findIndex((x) => x.id === m.id);
  if (existing >= 0) list[existing] = m;
  else list.push(m);
  if (m.chat_jid === wamState.activeJid && !m.from_me && document.hasFocus()) wamMarkActiveRead();
}

// wamAlert shows a toast. kind: info (something done) | note | error | warn
// We time toasts out ourselves: the library pauses its timer while the toast is
// hovered, which on a touch screen lasts until you tap somewhere else.
const wamToastTimers = new Map();
const WAM_TOAST_MS = 2000;
const wamToastKinds = { info: 'success', note: 'info', warn: 'warning', error: 'error' };
export function wamAlert(text, kind = 'info') {
  const type = wamToastKinds[kind];
  // The text is the id, so a repeating message does not pile up.
  toast[type](text, { id: text, duration: Infinity });
  clearTimeout(wamToastTimers.get(text));
  wamToastTimers.set(
    text,
    setTimeout(() => {
      toast.dismiss(text);
      wamToastTimers.delete(text);
    }, WAM_TOAST_MS)
  );
}

// wamApplyEvent reduces one WebSocket event into state.
export function wamApplyEvent(evt) {
  const d = evt.data;
  switch (evt.type) {
    case 'message.new':
      wamAddMessage(d);
      if (d.kind === 'call') wamState.callsVersion++;
      break;
    case 'message.edited':
      wamAddMessage(d);
      break;
    case 'event.updated': {
      const m = wamFindMsg(d.chat_jid, d.id);
      if (m) m.event = d.event;
      break;
    }
    case 'translation.updated': {
      const m = wamFindMsg(d.chat_jid, d.id);
      if (m) m.translation = d.translation;
      break;
    }
    case 'summary.updated': {
      const m = wamFindMsg(d.chat_jid, d.id);
      if (m) m.summary = d.summary;
      break;
    }
    case 'poll.updated': {
      const m = wamFindMsg(d.chat_jid, d.id);
      if (m) m.poll = d.poll;
      break;
    }
    case 'scheduled.updated':
      wamState.scheduledVersion[d.chat_jid] = (wamState.scheduledVersion[d.chat_jid] || 0) + 1;
      break;
    case 'reactions': {
      const m = wamFindMsg(d.chat_jid, d.id);
      if (m) m.reactions = d.reactions;
      break;
    }
    case 'message.revoked': {
      const m = wamFindMsg(d.chat_jid, d.id);
      if (m) {
        m.revoked_at = new Date().toISOString();
        m.text = '';
        m.revoked_by = d.revoked_by || '';
      }
      break;
    }
    case 'receipt':
      for (const id of d.ids) {
        const m = wamFindMsg(d.chat_jid, id);
        if (m) m.status = d.status;
      }
      {
        const chat = wamState.chats.find((c) => c.jid === d.chat_jid);
        if (chat?.last_msg_id && d.ids.includes(chat.last_msg_id)) chat.last_msg_status = d.status;
      }
      break;
    case 'chat.updated':
      wamUpsertChat(d);
      break;
    case 'chats.resync':
      wamLoadChats();
      wamLoadContacts().catch(() => {});
      if (wamState.activeJid) {
        delete wamState.messages[wamState.activeJid];
        wamOpenChat(wamState.activeJid);
      }
      break;
    case 'wa.status': {
      // Admin-only events carry the QR; don't let the public copy wipe it while pairing.
      const changed = wamState.waStatus?.state !== d.state || wamState.waStatus?.jid !== d.jid;
      if (d.qr || changed) wamState.waStatus = d;
      else wamState.waStatus = { ...d, qr: wamState.waStatus.qr };
      if (changed) wamLoadProfile().catch(() => {});
      break;
    }
    case 'lists.updated':
      wamLoadLists().catch(() => {});
      break;
    case 'contacts.updated':
      wamLoadContacts().catch(() => {});
      break;
    case 'alert':
      wamAlert(d.text, 'warn');
      break;
    case 'hooks.updated':
      // d is {hookName: on}. Keeps the chat header's moderation shield in step.
      if (wamState.config) wamState.config = { ...wamState.config, moderation_active: !!d.moderation };
      wamState.hooksVersion = (wamState.hooksVersion || 0) + 1;
      break;
  }
}
