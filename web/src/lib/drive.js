// Google Drive picker: sign in with Google (drive.file scope: only files the
// user picks), choose a file, and download it in the browser as a File to attach.
// Google Docs/Sheets/Slides are exported as PDF, like WhatsApp does for shared docs.

const wamScripts = {};
function wamLoadScript(src) {
  wamScripts[src] ??= new Promise((resolve, reject) => {
    const s = document.createElement('script');
    s.src = src;
    s.async = true;
    s.onload = resolve;
    s.onerror = () => reject(new Error("Couldn't load Google Drive. Check your connection."));
    document.head.appendChild(s);
  });
  return wamScripts[src];
}

let wamToken = null; // { access_token, expires_at }

async function wamDriveToken(cfg) {
  if (wamToken && wamToken.expires_at > Date.now() + 60000) return wamToken.access_token;
  await wamLoadScript('https://accounts.google.com/gsi/client');
  return new Promise((resolve, reject) => {
    const client = window.google.accounts.oauth2.initTokenClient({
      client_id: cfg.client_id,
      scope: 'https://www.googleapis.com/auth/drive.file',
      callback: (r) => {
        if (r.error) return reject(new Error(r.error_description || 'Google sign-in was cancelled'));
        wamToken = { access_token: r.access_token, expires_at: Date.now() + (r.expires_in || 3600) * 1000 };
        resolve(r.access_token);
      },
      error_callback: (e) => reject(new Error(e?.message || 'Google sign-in was cancelled')),
    });
    client.requestAccessToken({ prompt: '' });
  });
}

async function wamPicker() {
  await wamLoadScript('https://apis.google.com/js/api.js');
  await new Promise((resolve) => window.gapi.load('picker', resolve));
}

const WAM_EXPORT = {
  'application/vnd.google-apps.document': ['application/pdf', '.pdf'],
  'application/vnd.google-apps.spreadsheet': ['application/pdf', '.pdf'],
  'application/vnd.google-apps.presentation': ['application/pdf', '.pdf'],
  'application/vnd.google-apps.drawing': ['image/png', '.png'],
};

// wamPickFromDrive opens the picker; resolves to a File, or null if cancelled.
export async function wamPickFromDrive(cfg, maxBytes) {
  const [token] = await Promise.all([wamDriveToken(cfg), wamPicker()]);
  const doc = await new Promise((resolve) => {
    const gp = window.google.picker;
    const view = new gp.DocsView(gp.ViewId.DOCS).setIncludeFolders(true).setSelectFolderEnabled(false);
    new gp.PickerBuilder()
      .addView(view)
      .addView(new gp.DocsUploadView())
      .setOAuthToken(token)
      .setDeveloperKey(cfg.api_key)
      .setAppId(cfg.app_id)
      .setTitle('Attach from Google Drive')
      .setCallback((d) => {
        if (d.action === gp.Action.PICKED) resolve(d.docs[0]);
        else if (d.action === gp.Action.CANCEL) resolve(null);
      })
      .build()
      .setVisible(true);
  });
  if (!doc) return null;

  const exp = WAM_EXPORT[doc.mimeType];
  if (doc.mimeType?.startsWith('application/vnd.google-apps.') && !exp) throw new Error(`${doc.name} can't be attached (unsupported Google file type).`);
  if (!exp && doc.sizeBytes && Number(doc.sizeBytes) > maxBytes) throw new Error(`${doc.name} is larger than 16 MB`);
  const url = exp
    ? `https://www.googleapis.com/drive/v3/files/${encodeURIComponent(doc.id)}/export?mimeType=${encodeURIComponent(exp[0])}`
    : `https://www.googleapis.com/drive/v3/files/${encodeURIComponent(doc.id)}?alt=media`;
  const r = await fetch(url, { headers: { Authorization: `Bearer ${token}` } });
  if (!r.ok) throw new Error(`Couldn't download ${doc.name} from Google Drive (${r.status}).`);
  const blob = await r.blob();
  if (blob.size > maxBytes) throw new Error(`${doc.name} is larger than 16 MB`);
  const name = exp && !doc.name.toLowerCase().endsWith(exp[1]) ? doc.name + exp[1] : doc.name;
  return new File([blob], name, { type: exp ? exp[0] : doc.mimeType || blob.type });
}
