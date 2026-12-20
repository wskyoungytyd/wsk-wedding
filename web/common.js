// 화면 공용: 로그인 토큰, API 호출, 작은 도우미, 장면 파일 올리기
const token = sessionStorage.getItem('token');
const me = JSON.parse(sessionStorage.getItem('account') || '{}');
const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
const opt = (v, t) => { const o = document.createElement('option'); o.value = v; o.textContent = t; return o; };
const DAYS = ['일','월','화','수','목','금','토'];
const TYPE_LABEL = {super_admin: '슈퍼 관리자', system_admin: '시스템 관리자', venue_admin: '예식장 관리자', couple: '신랑·신부'};
const HOME = {couple: '/my', venue_admin: '/venue'};

function requireLogin(types) {
  if (!token) { location.href = '/login'; throw new Error('로그인 필요'); }
  if (types && !types.includes(me.accountType)) { location.href = HOME[me.accountType] || '/'; throw new Error('권한 없음'); }
}

async function api(method, url, body) {
  const r = await fetch(url, {method, headers: {'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json'},
    body: body ? JSON.stringify(body) : undefined});
  if (r.status === 401) { sessionStorage.clear(); location.href = '/login'; throw new Error('로그인 필요'); }
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(j.error || ('오류 ' + r.status));
  return j;
}

// 상단 바 공통 (빌드 표시, 이름, 메뉴, 로그아웃)
function topbar() {
  fetch('/api/public/version').then(r => r.json()).then(v => { const b = $('build'); if (!b) return; if (v.build) b.textContent = '빌드 ' + v.build; else b.remove(); }).catch(() => $('build')?.remove());
  if ($('who')) $('who').textContent = (me.name || '') + ' · ' + (TYPE_LABEL[me.accountType] || me.accountType || '');
  $('logout')?.addEventListener('click', () => { sessionStorage.clear(); location.href = '/login'; });
  const nav = $('nav');
  if (nav) {
    const links = [];
    if (['super_admin', 'system_admin', 'venue_admin'].includes(me.accountType)) links.push(['/', '웨딩 마스터']);
    if (me.accountType === 'venue_admin') links.push(['/venue', '배정·홀 관리']);
    if (me.accountType === 'super_admin') links.push(['/admin', '예식장·계정 관리']);
    for (const [href, t] of links) { const a = el('a', 'btn' + (location.pathname === href ? ' on' : ''), t); a.href = href; nav.append(a); }
  }
}

const fmtBytes = n => n == null ? '' : n > 1 << 30 ? (n / (1 << 30)).toFixed(1) + 'GB' : n > 1 << 20 ? (n / (1 << 20)).toFixed(1) + 'MB' : Math.max(1, Math.round(n / 1024)) + 'KB';

// 동영상 길이(초). 못 읽으면 null
function videoSeconds(file) {
  return new Promise(ok => {
    if (!file.type.startsWith('video/')) return ok(null);
    const v = document.createElement('video'); v.preload = 'metadata';
    v.onloadedmetadata = () => { URL.revokeObjectURL(v.src); ok(isFinite(v.duration) ? Math.round(v.duration * 10) / 10 : null); };
    v.onerror = () => ok(null);
    v.src = URL.createObjectURL(file);
  });
}

// target: hall_scene | wedding_scene. onProgress(0~1)
async function uploadMedia(target, id, file, onProgress) {
  const mime = file.type || 'application/octet-stream';
  const seconds = await videoSeconds(file);
  const {key, url} = await api('POST', '/api/media/upload-url', {target, id, fileName: file.name, mime, size: file.size, seconds});
  await new Promise((ok, bad) => {
    const x = new XMLHttpRequest();
    x.open('PUT', url);
    x.setRequestHeader('Content-Type', mime);
    x.upload.onprogress = e => e.lengthComputable && onProgress && onProgress(e.loaded / e.total);
    x.onload = () => x.status < 300 ? ok() : bad(new Error('업로드 실패 (' + x.status + ')'));
    x.onerror = () => bad(new Error('업로드 중 연결이 끊겼습니다'));
    x.send(file);
  });
  return api('POST', '/api/media/confirm', {target, id, key, seconds});
}

// 사진·동영상 미리보기 요소
function mediaPreview(url, type) {
  if (!url) return null;
  if (type === 'video') { const v = el('video', 'media'); v.src = url; v.controls = true; v.preload = 'metadata'; v.playsInline = true; return v; }
  const i = el('img', 'media'); i.src = url; i.alt = ''; i.loading = 'lazy'; return i;
}
