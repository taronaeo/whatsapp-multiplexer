// Thin fetch wrapper. Every state-changing request carries the CSRF header the server requires.

export class WamApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

// body is sent as JSON; rawBody (a string) is sent as-is with contentType;
// form (FormData) is sent as multipart, with the browser setting the boundary.
export async function wamApi(path, { method = 'GET', body, rawBody, contentType, form } = {}) {
  const headers = { 'X-Requested-With': 'wam' };
  if (form !== undefined) rawBody = form;
  else if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (rawBody !== undefined && form === undefined) headers['Content-Type'] = contentType || 'text/plain';
  const res = await fetch(path, {
    method,
    headers,
    credentials: 'same-origin',
    body: rawBody !== undefined ? rawBody : body !== undefined ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new WamApiError(res.status, data.error || res.statusText);
  return data;
}

const enc = encodeURIComponent;

export const wamFetchPublicConfig = () => wamApi('/api/config/public');
export const wamFetchMe = () => wamApi('/api/me');
export const wamLogout = () => wamApi('/auth/logout', { method: 'POST' });
export const wamFetchPushKey = () => wamApi('/api/push');
export const wamSavePush = (sub) => wamApi('/api/push', { method: 'POST', body: sub });
export const wamDeletePush = (endpoint) => wamApi('/api/push', { method: 'DELETE', body: { endpoint } });
export const wamFetchChats = () => wamApi('/api/chats');
export const wamFetchMessages = (jid, before) =>
  wamApi(`/api/chats/${enc(jid)}/messages?limit=50${before ? `&before=${before}` : ''}`);
export const wamSendText = (jid, text, quotedId) =>
  wamApi(`/api/chats/${enc(jid)}/messages`, { method: 'POST', body: { text, quoted_id: quotedId || '' } });

function wamMessageForm(text, quotedId, file, sendAt) {
  const f = new FormData();
  f.set('text', text || '');
  f.set('quoted_id', quotedId || '');
  if (sendAt) f.set('send_at', sendAt);
  if (file) f.set('file', file, file.name);
  return f;
}
// wamSendFile sends a file with an optional caption.
export const wamSendFile = (jid, text, quotedId, file) =>
  wamApi(`/api/chats/${enc(jid)}/messages`, { method: 'POST', form: wamMessageForm(text, quotedId, file) });
// wamScheduleMessage stores a message (text and/or file) to send at sendAt (ISO time).
export const wamScheduleMessage = (jid, text, quotedId, file, sendAt) =>
  wamApi(`/api/chats/${enc(jid)}/scheduled`, { method: 'POST', form: wamMessageForm(text, quotedId, file, sendAt) });
export const wamSendPoll = (jid, question, options, multiple) =>
  wamApi(`/api/chats/${enc(jid)}/polls`, { method: 'POST', body: { question, options, multiple } });
export const wamVotePoll = (jid, id, options) => wamApi(`/api/chats/${enc(jid)}/messages/${enc(id)}/vote`, { method: 'POST', body: { options } });
export const wamSendEvent = (jid, event) => wamApi(`/api/chats/${enc(jid)}/events`, { method: 'POST', body: event });
export const wamRespondEvent = (jid, id, response) =>
  wamApi(`/api/chats/${enc(jid)}/messages/${enc(id)}/rsvp`, { method: 'POST', body: { response } });
export const wamSendContactCard = (jid, name, phone) => wamApi(`/api/chats/${enc(jid)}/contact-cards`, { method: 'POST', body: { name, phone } });
export const wamFetchCalls = () => wamApi('/api/calls');
export const wamFetchChatInfo = (jid) => wamApi(`/api/chats/${enc(jid)}/info`);
export const wamSearchChat = (jid, q) => wamApi(`/api/chats/${enc(jid)}/search?q=${enc(q)}`);
export const wamFetchChatMedia = (jid, kind) => wamApi(`/api/chats/${enc(jid)}/media?kind=${enc(kind)}`);
export const wamFetchScheduled = (jid) => wamApi(`/api/scheduled?chat_jid=${enc(jid)}`);
export const wamCancelScheduled = (id) => wamApi(`/api/scheduled/${enc(id)}`, { method: 'DELETE' });
export const wamEditMessage = (jid, id, text) =>
  wamApi(`/api/chats/${enc(jid)}/messages/${enc(id)}`, { method: 'PATCH', body: { text } });
export const wamReactMessage = (jid, id, emoji) =>
  wamApi(`/api/chats/${enc(jid)}/messages/${enc(id)}/react`, { method: 'POST', body: { emoji } });
export const wamDeleteMessage = (jid, id) =>
  wamApi(`/api/chats/${enc(jid)}/messages/${enc(id)}`, { method: 'DELETE' });
export const wamSetModeration = (jid, enabled) => wamApi(`/api/chats/${enc(jid)}/moderation`, { method: 'PUT', body: { enabled } });
export const wamFetchHooks = () => wamApi('/api/admin/hooks');
export const wamSwitchHook = (name, on) => wamApi(`/api/admin/hooks/${enc(name)}`, { method: 'PUT', body: { on } });
export const wamFetchAccess = () => wamApi('/api/admin/access');
export const wamGrantAccess = (email) => wamApi('/api/admin/access', { method: 'POST', body: { email } });
export const wamRevokeAccess = (email) => wamApi(`/api/admin/access/${enc(email)}`, { method: 'DELETE' });
export const wamMarkRead = (jid) => wamApi(`/api/chats/${enc(jid)}/read`, { method: 'POST' });
export const wamFetchAttribution = (jid, id) =>
  wamApi(`/api/chats/${enc(jid)}/messages/${enc(id)}/attribution`);

export const wamFetchWAStatus = () => wamApi('/api/wa/status');
export const wamFetchWAProfile = () => wamApi('/api/wa/profile');
export const wamStartPairing = () => wamApi('/api/admin/wa/pair', { method: 'POST' });
export const wamPairPhone = (phone) => wamApi('/api/admin/wa/pair-phone', { method: 'POST', body: { phone } });
export const wamUnlinkWA = () => wamApi('/api/admin/wa/logout', { method: 'POST' });
export const wamFetchAudit = (params) => wamApi('/api/admin/audit?' + new URLSearchParams(params));
export const wamVerifyAudit = () => wamApi('/api/admin/audit/verify');

export const wamFetchContacts = () => wamApi('/api/contacts');
export const wamFetchLists = () => wamApi('/api/lists');
export const wamSaveList = ({ id, name, members }) =>
  wamApi(id ? `/api/lists/${id}` : '/api/lists', { method: id ? 'PUT' : 'POST', body: { name, members } });
export const wamDeleteList = (id) => wamApi(`/api/lists/${id}`, { method: 'DELETE' });
export const wamSendList = (id, text) => wamApi(`/api/lists/${id}/send`, { method: 'POST', body: { text } });
export const wamFetchPhoneContacts = () => wamApi('/api/wa/contacts');
export const wamFetchParticipants = (jid) => wamApi(`/api/chats/${encodeURIComponent(jid)}/participants`);
export const wamSaveContact = (contact) => wamApi('/api/contacts', { method: 'POST', body: contact });
export const wamDeleteContact = (jid) => wamApi(`/api/contacts/${enc(jid)}`, { method: 'DELETE' });
export const wamImportContacts = (csv, { dryRun = false } = {}) =>
  wamApi(`/api/contacts/import${dryRun ? '?dry_run=1' : ''}`, { method: 'POST', rawBody: csv, contentType: 'text/csv' });
