// 예식장 → 홀 → {시간대, 기본 장면} 관리 화면 조각 (슈퍼 관리자·예식장 관리자 공용)
// HallManager(box, statsBox).show(venueId)

function formDialog(title, fields, onSave, onDelete) {
  // fields: [{name, label, type, options, full, value, placeholder, min, step}]
  const d = el('dialog'), f = el('form'); f.method = 'dialog';
  f.append(el('h2', null, title));
  const g = el('div', 'grid');
  for (const x of fields) {
    const l = el('label', x.full ? 'full' : null, x.label + ' ');
    let i;
    if (x.type === 'select') { i = el('select'); x.options.forEach(([v, t]) => i.append(opt(v, t))); }
    else if (x.type === 'textarea') { i = el('textarea'); i.rows = 2; }
    else if (x.type === 'checkbox') { i = el('input'); i.type = 'checkbox'; l.className = 'check' + (x.full ? ' full' : ''); }
    else { i = el('input'); i.type = x.type || 'text'; if (x.min != null) i.min = x.min; if (x.step) i.step = x.step; }
    i.name = x.name; if (x.placeholder) i.placeholder = x.placeholder; if (x.required) i.required = true;
    if (x.type === 'checkbox') i.checked = !!x.value; else i.value = x.value ?? '';
    l.append(i); g.append(l);
  }
  const msg = el('div', 'msg'), act = el('div', 'actions');
  if (onDelete) { const b = el('button', 'danger left', '삭제'); b.type = 'button'; b.addEventListener('click', async () => {
    try { if (await onDelete()) { d.close(); } } catch (e) { msg.textContent = e.message; } }); act.append(b); }
  const c = el('button', null, '닫기'); c.type = 'button'; c.addEventListener('click', () => d.close());
  const s = el('button', 'primary', '저장'); s.type = 'submit';
  act.append(c, s); f.append(g, msg, act); d.append(f); document.body.append(d);
  f.addEventListener('submit', async e => {
    e.preventDefault(); s.disabled = true; msg.textContent = '';
    const v = {};
    for (const x of fields) {
      const i = f.elements[x.name];
      v[x.name] = x.type === 'checkbox' ? i.checked : x.type === 'number' ? (i.value === '' ? null : Number(i.value)) : i.value;
    }
    try { await onSave(v); d.close(); } catch (err) { msg.textContent = err.message; } finally { s.disabled = false; }
  });
  d.addEventListener('close', () => d.remove());
  d.showModal();
}

function HallManager(box, statsBox) {
  let venueId = null, halls = [];
  const reload = async () => { halls = await api('GET', '/api/manage/venues/' + venueId + '/halls'); render(); };

  function hallDialog(h) {
    formDialog(h ? '홀 수정' : '홀 등록', [
      {name: 'name', label: '홀 이름 *', required: true, full: true, value: h?.name},
      {name: 'floor', label: '층', value: h?.floor},
      {name: 'ceremonyType', label: '예식 형태', value: h?.ceremonyType, placeholder: '예: 분리예식, 동시예식'},
      {name: 'ceremonyMinutes', label: '예식 시간(분)', type: 'number', min: 0, value: h?.ceremonyMinutes},
      {name: 'intervalMinutes', label: '예식 간격(분)', type: 'number', min: 0, value: h?.intervalMinutes},
      {name: 'seatedCapacity', label: '착석 인원', type: 'number', min: 0, value: h?.seatedCapacity},
      {name: 'maxCapacity', label: '최대 인원', type: 'number', min: 0, value: h?.maxCapacity},
      {name: 'minGuarantee', label: '최소 보증 인원', type: 'number', min: 0, value: h?.minGuarantee},
      {name: 'rentalFee', label: '대관료(원)', type: 'number', min: 0, step: 10000, value: h?.rentalFee},
      {name: 'mealPrice', label: '식대(1인, 원)', type: 'number', min: 0, step: 1000, value: h?.mealPrice},
      {name: 'mood', label: '분위기', value: h?.mood, placeholder: '예: 밝은, 어두운, 채플'},
      {name: 'sortOrder', label: '정렬 순서', type: 'number', value: h?.sortOrder ?? 0},
      {name: 'isActive', label: '사용 중', type: 'checkbox', value: h ? h.isActive : true},
      {name: 'memo', label: '메모', type: 'textarea', full: true, value: h?.memo},
    ], async v => {
      if (h) await api('PUT', '/api/manage/halls/' + h.hallId, v);
      else await api('POST', '/api/manage/halls', {...v, venueId});
      await reload();
    }, h && (async () => {
      if (!confirm(h.name + ' 홀을 삭제할까요? 시간대·기본 장면도 함께 지워집니다.')) return false;
      await api('DELETE', '/api/manage/halls/' + h.hallId); await reload(); return true;
    }));
  }

  function slotDialog(h, s) {
    formDialog((s ? '시간대 수정' : '시간대 등록') + ' · ' + h.name, [
      {name: 'weekday', label: '요일', type: 'select', options: [['', '매일'], ...DAYS.map((d, i) => [String(i), d + '요일'])], value: s?.weekday == null ? '' : String(s.weekday)},
      {name: 'label', label: '이름', value: s?.label, placeholder: '예: 1부, 점심'},
      {name: 'startTime', label: '시작 *', type: 'time', required: true, value: s?.startTime},
      {name: 'endTime', label: '끝', type: 'time', value: s?.endTime},
      {name: 'sortOrder', label: '정렬 순서', type: 'number', value: s?.sortOrder ?? 0},
      {name: 'isActive', label: '사용 중', type: 'checkbox', value: s ? s.isActive : true},
    ], async v => {
      const body = {...v, weekday: v.weekday === '' ? null : Number(v.weekday)};
      if (s) await api('PUT', '/api/manage/slots/' + s.timeSlotId, body);
      else await api('POST', '/api/manage/slots', {...body, hallId: h.hallId});
      await reload();
    }, s && (async () => {
      if (!confirm('이 시간대를 삭제할까요?')) return false;
      await api('DELETE', '/api/manage/slots/' + s.timeSlotId); await reload(); return true;
    }));
  }

  function sceneDialog(h, s) {
    formDialog((s ? '기본 장면 수정' : '기본 장면 등록') + ' · ' + h.name, [
      {name: 'seq', label: '순서', type: 'number', min: 1, value: s?.seq ?? (h.scenes.length + 1)},
      {name: 'name', label: '장면 이름 *', required: true, value: s?.name, placeholder: '예: 신랑 입장'},
      {name: 'mediaType', label: '넣을 파일', type: 'select', options: [['photo', '사진'], ['video', '동영상']], value: s?.mediaType || 'photo'},
      {name: 'maxMediaSeconds', label: '동영상 최대 길이(초)', type: 'number', min: 1, value: s?.maxMediaSeconds},
      {name: 'startOffsetMin', label: '시작(분, 예식 시작 기준)', type: 'number', value: s?.startOffsetMin},
      {name: 'durationMin', label: '길이(분)', type: 'number', min: 0, value: s?.durationMin},
      {name: 'musicTitle', label: '곡 제목', value: s?.musicTitle},
      {name: 'musicArtist', label: '가수·연주', value: s?.musicArtist},
      {name: 'performer', label: '진행·연출', value: s?.performer},
      {name: 'lighting', label: '조명', value: s?.lighting},
      {name: 'props', label: '소품', value: s?.props},
      {name: 'isOptional', label: '선택 장면 (빼도 됨)', type: 'checkbox', value: s?.isOptional},
      {name: 'description', label: '설명 (신랑·신부에게 보임)', type: 'textarea', full: true, value: s?.description},
      {name: 'memo', label: '메모', type: 'textarea', full: true, value: s?.memo},
    ], async v => {
      if (s) await api('PUT', '/api/manage/scenes/' + s.hallSceneId, v);
      else await api('POST', '/api/manage/scenes', {...v, hallId: h.hallId});
      await reload();
    }, s && (async () => {
      if (!confirm(s.name + ' 장면을 삭제할까요?')) return false;
      await api('DELETE', '/api/manage/scenes/' + s.hallSceneId); await reload(); return true;
    }));
  }

  function sceneCard(h, s) {
    const c = el('div', 'wcard scene st-' + (s.sampleUrl ? '완료' : '준비중'));
    const top = el('div', 'wc-top');
    top.append(el('div', 'wc-title', s.seq + '. ' + s.name), el('div', 'wc-right', s.mediaType === 'video' ? '동영상' + (s.maxMediaSeconds ? ' ≤' + s.maxMediaSeconds + '초' : '') : '사진'));
    c.append(top, el('div', 'wc-sub', [s.startOffsetMin != null && '+' + s.startOffsetMin + '분', s.durationMin != null && s.durationMin + '분간',
      s.musicTitle && '♪ ' + s.musicTitle + (s.musicArtist ? ' - ' + s.musicArtist : ''), s.description].filter(Boolean).join('   ') || ' '));
    const pv = mediaPreview(s.sampleUrl, s.mediaType); if (pv) c.append(pv);
    const row = el('div', 'chips');
    if (s.isOptional) row.append(el('span', 'chip', '선택'));
    const file = el('input'); file.type = 'file'; file.accept = s.mediaType === 'video' ? 'video/*' : 'image/*'; file.hidden = true;
    const up = el('button', 'sm', s.sampleUrl ? '샘플 파일 바꾸기' : '샘플 파일 올리기');
    const prog = el('span', 'muted small');
    up.addEventListener('click', e => { e.stopPropagation(); file.click(); });
    file.addEventListener('click', e => e.stopPropagation());
    file.addEventListener('change', async () => {
      const f = file.files[0]; if (!f) return; up.disabled = true;
      try { await uploadMedia('hall_scene', s.hallSceneId, f, p => prog.textContent = Math.round(p * 100) + '%'); await reload(); }
      catch (err) { prog.textContent = err.message; up.disabled = false; }
    });
    row.append(up, file, prog);
    if (s.sampleUrl) { const rm = el('button', 'sm danger', '샘플 삭제'); rm.addEventListener('click', async e => { e.stopPropagation();
      if (!confirm('샘플 파일을 지울까요?')) return; try { await api('POST', '/api/media/remove', {target: 'hall_scene', id: s.hallSceneId}); await reload(); } catch (err) { alert(err.message); } }); row.append(rm); }
    c.append(row);
    c.addEventListener('click', () => sceneDialog(h, s));
    return c;
  }

  function render() {
    box.replaceChildren();
    if (statsBox) {
      const st = (l, v) => { const c = el('div', 'stat'); c.append(el('div', 'stat-l', l), el('div', 'stat-v', v)); return c; };
      statsBox.replaceChildren(st('홀', halls.length + '개'), st('시간대', halls.reduce((a, h) => a + h.slots.length, 0) + '개'),
        st('기본 장면', halls.reduce((a, h) => a + h.scenes.length, 0) + '개'),
        st('샘플 없는 장면', halls.reduce((a, h) => a + h.scenes.filter(s => !s.sampleUrl).length, 0) + '개'));
    }
    const addHall = el('button', 'primary', '+ 홀 등록'); addHall.addEventListener('click', () => hallDialog());
    const bar = el('div', 'legend'); bar.append(el('span', 'muted small', '홀을 누르면 수정, 시간대·장면을 누르면 수정합니다'), el('span', 'sp'), addHall);
    box.append(bar);
    if (!halls.length) { box.append(el('div', 'empty', '등록된 홀이 없습니다. [+ 홀 등록]을 눌러 시작하세요.')); return; }
    for (const h of halls) {
      const sec = el('section', 'group' + (h.isActive ? '' : ' off')), head = el('div', 'g-head');
      const t = el('span', 'g-title link', h.name); t.addEventListener('click', () => hallDialog(h));
      head.append(t);
      [h.floor, h.ceremonyType, h.seatedCapacity != null && '착석 ' + h.seatedCapacity + '명', h.ceremonyMinutes != null && '예식 ' + h.ceremonyMinutes + '분',
       !h.isActive && '사용 안 함'].filter(Boolean).forEach(x => head.append(el('span', 'tag', x)));
      // 시간대
      const slots = el('div', 'slots'); slots.append(el('span', 'sub-title', '시간대'));
      for (const s of h.slots) {
        const c = el('button', 'slot' + (s.isActive ? '' : ' off'), (s.weekday == null ? '매일' : DAYS[s.weekday]) + ' ' + s.startTime + (s.endTime ? '~' + s.endTime : '') + (s.label ? ' ' + s.label : ''));
        c.addEventListener('click', () => slotDialog(h, s)); slots.append(c);
      }
      const as = el('button', 'sm', '+ 시간대'); as.addEventListener('click', () => slotDialog(h)); slots.append(as);
      // 기본 장면
      const sh = el('div', 'slots'); sh.append(el('span', 'sub-title', '기본 장면 ' + h.scenes.length + '개'));
      const ac = el('button', 'sm', '+ 장면'); ac.addEventListener('click', () => sceneDialog(h)); sh.append(ac);
      const body = el('div', 'g-body'); h.scenes.forEach(s => body.append(sceneCard(h, s)));
      sec.append(head, slots, sh, body); box.append(sec);
    }
  }

  return {
    async show(id) { venueId = id; if (!id) { box.replaceChildren(el('div', 'empty', '예식장을 고르세요')); return; }
      try { await reload(); } catch (e) { box.replaceChildren(el('div', 'empty', e.message)); } },
  };
}
