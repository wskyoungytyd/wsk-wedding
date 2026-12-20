-- 슈퍼 관리자: 예식장 등록·수정·삭제, 예식장 관리자 계정 만들기·지정. 모든 예식 조회.
alter table public.app_accounts drop constraint if exists app_accounts_account_type_check;
alter table public.app_accounts add constraint app_accounts_account_type_check
  check (account_type = any (array['super_admin','system_admin','venue_admin','couple']));

create or replace function public.is_super_admin() returns boolean
language sql stable security definer set search_path = public as $$
  select exists (select 1 from public.app_accounts
                  where account_id = (select auth.uid()) and account_type = 'super_admin' and is_active);
$$;
revoke all on function public.is_super_admin() from public, anon;
grant execute on function public.is_super_admin() to authenticated;

-- 계정: 슈퍼 관리자는 전체 조회, 예식장 관리자·신랑신부 계정 생성·수정
grant select, insert on public.app_accounts to authenticated;
grant update (name, phone, email, password, is_active) on public.app_accounts to authenticated;
drop policy if exists app_accounts_super_select on public.app_accounts;
create policy app_accounts_super_select on public.app_accounts for select to authenticated using ((select public.is_super_admin()));
drop policy if exists app_accounts_super_insert on public.app_accounts;
create policy app_accounts_super_insert on public.app_accounts for insert to authenticated
  with check ((select public.is_super_admin()) and account_type in ('venue_admin','couple'));
drop policy if exists app_accounts_super_update on public.app_accounts;
create policy app_accounts_super_update on public.app_accounts for update to authenticated
  using ((select public.is_super_admin()) and account_type in ('venue_admin','couple'))
  with check ((select public.is_super_admin()) and account_type in ('venue_admin','couple'));

-- 예식장
drop policy if exists venues_super_all on public.venues;
create policy venues_super_all on public.venues for all to authenticated
  using ((select public.is_super_admin())) with check ((select public.is_super_admin()));

-- 예식장 관리자 지정
drop policy if exists venue_admins_super_all on public.venue_admins;
create policy venue_admins_super_all on public.venue_admins for all to authenticated
  using ((select public.is_super_admin())) with check ((select public.is_super_admin()));

-- 홀·시간대도 대신 관리 가능
drop policy if exists venue_halls_super_all on public.venue_halls;
create policy venue_halls_super_all on public.venue_halls for all to authenticated
  using ((select public.is_super_admin())) with check ((select public.is_super_admin()));
drop policy if exists hall_time_slots_super_all on public.hall_time_slots;
create policy hall_time_slots_super_all on public.hall_time_slots for all to authenticated
  using ((select public.is_super_admin())) with check ((select public.is_super_admin()));

-- 예식은 전체 조회만
drop policy if exists weddings_super_select on public.weddings;
create policy weddings_super_select on public.weddings for select to authenticated using ((select public.is_super_admin()));

-- 테스트 계정 (테스트 단계: 비밀번호 평문, 운영 전 해시로 변경)
insert into public.app_accounts (login_id, password, account_type, name)
values ('superadmin', 'superadmin', 'super_admin', '슈퍼 관리자')
on conflict (login_id) do nothing;

-- 슈퍼 관리자가 등록한 예식장은 슈퍼 관리자를 owner 로 넣지 않음 (관리자는 따로 지정)
create or replace function public.add_venue_owner() returns trigger
language plpgsql security definer set search_path = public as $$
begin
  if new.created_by is not null and not exists (
       select 1 from public.app_accounts where account_id = new.created_by and account_type = 'super_admin') then
    insert into public.venue_admins (venue_id, account_id, role)
    values (new.venue_id, new.created_by, 'owner')
    on conflict do nothing;
  end if;
  return new;
end;
$$;
