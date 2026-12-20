-- 홀·시간대·기본 장면은 슈퍼 관리자도 관리, 신랑·신부 가입과 배정
drop policy if exists hall_scenes_super_all on public.hall_scenes;
create policy hall_scenes_super_all on public.hall_scenes for all to authenticated
  using ((select public.is_super_admin())) with check ((select public.is_super_admin()));
drop policy if exists wedding_scenes_super_select on public.wedding_scenes;
create policy wedding_scenes_super_select on public.wedding_scenes for select to authenticated using ((select public.is_super_admin()));

-- 가입할 때 고른 신랑/신부
alter table public.app_accounts add column if not exists couple_role text
  check (couple_role in ('groom','bride'));

-- 아직 예식이 없는 신랑·신부 계정 (예식장 관리자·슈퍼 관리자만)
create or replace function public.list_unassigned_couples()
returns table (account_id uuid, login_id text, name text, phone text, couple_role text, created_at timestamptz)
language plpgsql stable security definer set search_path = public as $$
begin
  if not (public.is_super_admin() or exists (select 1 from public.venue_admins va where va.account_id = (select auth.uid()))) then
    raise exception '예식장 관리자만 볼 수 있습니다';
  end if;
  return query
    select a.account_id, a.login_id, a.name, a.phone, a.couple_role, a.created_at
      from public.app_accounts a
     where a.account_type = 'couple' and a.is_active
       and not exists (select 1 from public.wedding_members m where m.account_id = a.account_id)
     order by a.created_at desc;
end;
$$;
revoke all on function public.list_unassigned_couples() from public, anon;
grant execute on function public.list_unassigned_couples() to authenticated;

-- 예식장 관리자가 배정할 때도 장면을 복사할 수 있게 (권한은 직접 확인)
create or replace function public.copy_hall_scenes_to_wedding(p_wedding_id uuid)
returns integer language plpgsql security definer set search_path = public as $$
declare
  v_hall uuid;
  v_count integer;
begin
  if not (public.is_wedding_member(p_wedding_id, array['owner','groom','bride','editor'])
          or coalesce(public.wedding_venue_admin(p_wedding_id), false) or public.is_super_admin()) then
    raise exception '이 예식의 장면을 만들 권한이 없습니다';
  end if;
  select w.hall_id into v_hall from public.weddings w where w.wedding_id = p_wedding_id;
  if v_hall is null then
    raise exception '웨딩에 홀이 선택되지 않았습니다';
  end if;
  if exists (select 1 from public.wedding_scenes ws where ws.wedding_id = p_wedding_id) then
    return 0;
  end if;
  insert into public.wedding_scenes
    (wedding_id, hall_scene_id, seq, name, description, start_offset_min, duration_min,
     music_title, music_artist, performer, lighting, props, memo, media_type, created_by)
  select p_wedding_id, s.hall_scene_id, s.seq, s.name, s.description, s.start_offset_min, s.duration_min,
         s.music_title, s.music_artist, s.performer, s.lighting, s.props, s.memo, s.media_type, (select auth.uid())
  from public.hall_scenes s
  where s.hall_id = v_hall
  order by s.seq;
  get diagnostics v_count = row_count;
  return v_count;
end;
$$;
revoke all on function public.copy_hall_scenes_to_wedding(uuid) from public, anon;
grant execute on function public.copy_hall_scenes_to_wedding(uuid) to authenticated;
