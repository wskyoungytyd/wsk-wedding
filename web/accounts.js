// 슈퍼 관리자 · 계정·권한 탭 (admin.html 안에서 사용)
let accountRows = [], accountTypes = [];
const typeLabel = t => accountTypes.find(x => x.accountType === t)?.label || TYPE_LABEL[t] || t;

async function loadAccounts() {
  const box = $('groups');
  try {
    [accountRows, accountTypes] = await Promise.all([api('GET', '/api/admin/accounts'), api('GET', '/api/admin/types')]);
  } catch (e) { box.replaceChildren(el('div', 'empty', e.message)); return; }
  renderAccounts();
}

function renderAccounts() {
  const box = $('groups'); box.replaceChildren();
  const st = (l, v) => { const c = el('div', 'stat'); c.append(el('div', 'stat-l', l), el('div', 'stat-v', v)); return c; };
  $('stats').replaceChildren(st('전체 계정', accountRows.length + '개'), ...accountTypes.map(t => st(t.label, t.accountCount + '개')),
    st('비활성', accountRows.filter(a => !a.isActive).length + '개'));

  // 권한 유형
  const tsec = el('section', 'group'), th = el('div', 'g-head');
  th.append(el('span', 'g-title', '권한 유형'), el('span', 'tag', accountTypes.length + '개'), el('span', 'sp'));
  const addT = el('button', 'sm', '+ 권한 유형'); addT.addEventListener('click', () => typeDialog()); th.append(addT);
  const tb = el('div', 'g-body');
  for (const t of accountTypes) {
    const c = el('div', 'wcard st-' + (t.isBuiltin ? '확정' : '완료'));
    const top = el('div', 'wc-top'); top.append(el('div', 'wc-title', t.label), el('div', 'wc-right', t.accountType));
    const chips = el('div', 'chips'); chips.append(el('span', 'chip', '계정 ' + t.accountCount + '개'));
    if (t.isBuiltin) chips.append(el('span', 'chip c-확정', '기본 유형'));
    c.append(top, el('div', 'wc-sub', t.description || ' '), chips);
    c.addEventListener('click', () => typeDialog(t)); tb.append(c);
  }
  tsec.append(th, tb); box.append(tsec);

  // 계정: 유형별 묶음
  const q = el('input'); q.placeholder = '아이디·이름·연락처·예식장 검색'; q.className = 'search';
  const bar = el('div', 'legend'); bar.append(q); box.append(bar);
  const list = el('div'); box.append(list);
  const draw = () => {
    list.replaceChildren();
    const k = q.value.trim();
    for (const t of accountTypes) {
      const rows = accountRows.filter(a => a.accountType === t.accountType &&
        (!k || [a.loginId, a.name, a.phone, a.email, ...a.venues].join(' ').includes(k)));
      if (!rows.length) continue;
      const sec = el('section', 'group'), head = el('div', 'g-head'), body = el('div', 'g-body');
      head.append(el('span', 'g-title', t.label), el('span', 'tag', rows.length + '개'));
      for (const a of rows) {
        const c = el('div', 'wcard st-' + (a.isActive ? '완료' : '취소'));
        const top = el('div', 'wc-top');
        top.append(el('div', 'wc-title', a.loginId + '  ' + a.name), el('div', 'wc-right', a.isActive ? '사용 중' : '비활성'));
        c.append(top, el('div', 'wc-sub', [a.phone, a.email, a.lastLoginAt && '최근 로그인 ' + a.lastLoginAt].filter(Boolean).join('   ') || ' '));
        const chips = el('div', 'chips');
        if (a.coupleRole) chips.append(el('span', 'chip', a.coupleRole === 'groom' ? '신랑' : '신부'));
        a.venues.forEach(v => chips.append(el('span', 'chip c-확정', v)));
        if (a.weddingCount) chips.append(el('span', 'chip', '예식 ' + a.weddingCount));
        if (a.hasPhoto) chips.append(el('span', 'chip', '얼굴 사진'));
        chips.append(el('span', 'chip muted', '가입 ' + a.createdAt));
        c.append(chips);
        if (a.accountType !== 'super_admin') c.addEventListener('click', () => accountDialog(a)); else c.style.cursor = 'default';
        body.append(c);
      }
      sec.append(head, body); list.append(sec);
    }
  };
  q.addEventListener('input', draw); draw();
}

const typeOptions = () => accountTypes.filter(t => t.accountType !== 'super_admin').map(t => [t.accountType, t.label]);
const roleOptions = [['', '-'], ['groom', '신랑'], ['bride', '신부']];

function accountDialog(a) {
  formDialog(a ? '계정 수정 · ' + a.loginId : '계정 만들기', [
    ...(a ? [] : [{name: 'loginId', label: '아이디 *', required: true, placeholder: '영문·숫자 4~30자'}]),
    {name: 'name', label: '이름 *', required: true, value: a?.name},
    {name: 'accountType', label: '권한 유형', type: 'select', options: typeOptions(), value: a?.accountType || 'venue_admin'},
    {name: 'coupleRole', label: '신랑/신부 (신랑·신부 계정)', type: 'select', options: roleOptions, value: a?.coupleRole || ''},
    {name: 'phone', label: '연락처', value: a?.phone},
    {name: 'email', label: '이메일', type: 'email', value: a?.email},
    {name: 'password', label: a ? '새 비밀번호 (바꿀 때만)' : '비밀번호 *', required: !a},
    ...(a ? [{name: 'isActive', label: '사용 중', type: 'checkbox', value: a.isActive}] : []),
  ], async v => {
    if (a) await api('PUT', '/api/admin/accounts/' + a.accountId, v);
    else await api('POST', '/api/admin/accounts', v);
    await loadAccounts();
  });
}

function typeDialog(t) {
  formDialog(t ? '권한 유형 수정' : '권한 유형 추가', [
    ...(t ? [] : [{name: 'accountType', label: '코드 * (영문 소문자)', required: true, placeholder: '예: venue_staff'}]),
    {name: 'label', label: '이름 *', required: true, value: t?.label},
    {name: 'sortOrder', label: '정렬 순서', type: 'number', value: t?.sortOrder ?? 10},
    {name: 'description', label: '설명 (할 수 있는 일)', type: 'textarea', full: true, value: t?.description},
  ], async v => {
    if (t) await api('PUT', '/api/admin/types/' + t.accountType, v);
    else await api('POST', '/api/admin/types', v);
    await loadAccounts();
  }, t && !t.isBuiltin && (async () => {
    if (!confirm(t.label + ' 유형을 삭제할까요?')) return false;
    await api('DELETE', '/api/admin/types/' + t.accountType); await loadAccounts(); return true;
  }));
}

function openAccount() { accountDialog(); }
