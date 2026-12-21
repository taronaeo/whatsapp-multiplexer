import { wamState } from './state.svelte.js';

// Names from the organisation's contacts win over WhatsApp profile names.
export function wamContactFor(jid) {
  return jid ? wamState.contactsByJid[jid] : undefined;
}

export function wamChatTitle(chat) {
  const contact = wamContactFor(chat?.jid);
  if (contact) return contact.name;
  if (chat?.name) return chat.name;
  return wamJidLabel(chat?.jid || '');
}

export function wamSenderName(m) {
  return wamContactFor(m.sender_jid)?.name || m.sender_name || wamJidLabel(m.sender_jid || '');
}

// "+65 8611 4366" for Singapore numbers; others as they are.
export function wamPhoneLabel(digits) {
  return /^65\d{8}$/.test(digits) ? `+65 ${digits.slice(2, 6)} ${digits.slice(6)}` : `+${digits}`;
}

export function wamJidLabel(jid) {
  const [user, server] = jid.split('@');
  if (server === 's.whatsapp.net') return '+' + user.split(':')[0];
  return user;
}

// A sample CSV that the importer accepts, offered as a download.
export const WAM_CONTACTS_TEMPLATE = 'name,phone,list,notes\r\nJane Tan,+65 9123 4567,,Prefers mornings\r\n';

export function wamInitials(name) {
  const parts = (name || '?').replace(/[^\p{L}\p{N} ]/gu, '').trim().split(/\s+/);
  return ((parts[0]?.[0] || '?') + (parts[1]?.[0] || '')).toUpperCase();
}

export function wamTime(ts) {
  return new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export function wamListTime(ts) {
  const d = new Date(ts);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return wamTime(ts);
  const y = new Date(now);
  y.setDate(now.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return 'Yesterday';
  if (now - d < 6 * 864e5) return d.toLocaleDateString([], { weekday: 'long' });
  return d.toLocaleDateString();
}

export function wamDayLabel(ts) {
  const d = new Date(ts);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return 'Today';
  const y = new Date(now);
  y.setDate(now.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return 'Yesterday';
  return d.toLocaleDateString([], { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric' });
}

// Deterministic color per sender for group names.
const palette = ['#ff70a0', '#53bdeb', '#ff916e', '#a791ff', '#21c063', '#f15c6d', '#e3a400', '#06cf9c'];
export function wamSenderColor(jid) {
  let h = 0;
  for (const c of jid || '') h = (h * 31 + c.charCodeAt(0)) | 0;
  return palette[Math.abs(h) % palette.length];
}

export const WAM_EDIT_WINDOW_MS = 15 * 60 * 1000;

// Muted background + bright foreground pairs, picked per chat for avatars.
const avatarPalette = [
  { bg: 'rgba(33, 192, 99, 0.18)', fg: '#21c063' },
  { bg: 'rgba(83, 189, 235, 0.18)', fg: '#53bdeb' },
  { bg: 'rgba(167, 145, 255, 0.2)', fg: '#a791ff' },
  { bg: 'rgba(255, 145, 110, 0.2)', fg: '#ff916e' },
  { bg: 'rgba(255, 112, 160, 0.2)', fg: '#ff70a0' },
  { bg: 'rgba(255, 196, 0, 0.18)', fg: '#e3a400' },
];
export function wamAvatarColors(jid) {
  let h = 0;
  for (const c of jid || '') h = (h * 31 + c.charCodeAt(0)) | 0;
  return avatarPalette[Math.abs(h) % avatarPalette.length];
}

// WhatsApp writes a mention as "@" + a number or private ID (sometimes a full-width "＠").
const WAM_MENTION_RE = /[@＠](\d{5,20})/g;

// wamMentionLabel names a mentioned person: organisation contact, then the phone's name, then the number.
export function wamMentionLabel(mention) {
  return wamContactFor(mention.jid)?.name || mention.name || wamJidLabel(mention.jid);
}

// wamTextParts splits message text into plain strings and resolved @mentions.
export function wamTextParts(text, mentions) {
  if (!text || !mentions?.length) return [{ text: text || '' }];
  const byToken = Object.fromEntries(mentions.map((m) => [m.token, m]));
  const parts = [];
  let last = 0;
  for (const match of text.matchAll(WAM_MENTION_RE)) {
    const mention = byToken[match[1]];
    if (!mention) continue;
    if (match.index > last) parts.push({ text: text.slice(last, match.index) });
    parts.push({ mention: '@' + wamMentionLabel(mention) });
    last = match.index + match[0].length;
  }
  if (last < text.length) parts.push({ text: text.slice(last) });
  return parts;
}

// The full-screen viewers' round buttons: the chat header's glass pill, on black.
export const WAM_VIEWER_BUTTON =
  'grid size-12 place-items-center rounded-full border border-white/10 bg-white/10 shadow-[0_6px_24px_-8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.12)] backdrop-blur-xl backdrop-saturate-150 hover:bg-white/20';
