-- 권한 유형(계정 종류)을 표로 관리. 슈퍼 관리자가 이름·설명을 바꾸고 새 유형을 추가할 수 있음.
create table if not exists public.account_types (
  account_type text primary key check (account_type ~ '^[a-z][a-z0-9_]{1,29}$'),
  label        text not null,
  description  text,
  sort_order   integer not null default 0,
  is_builtin   boolean not null default false,   -- 프로그램이 쓰는 기본 유형 (삭제 불가)
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now()
);
insert into public.account_types (account_type, label, description, sort_order, is_builtin) values
  ('super_admin',  '슈퍼 관리자',   '예식장 등록, 예식장 관리자 지정, 계정·권한 관리', 1, true),
  ('system_admin', '시스템 관리자', '운영 점검용 계정', 2, true),
  ('venue_admin',  '예식장 관리자', '자기 예식장의 홀·시간대·기본 장면 관리, 신랑·신부 배정', 3, true),
  ('couple',       '신랑·신부',     '가입 후 예식 장면에 사진·동영상 올리기', 4, true)
on conflict (account_type) do nothing;

alter table public.app_accounts drop constraint if exists app_accounts_account_type_check;
alter table public.app_accounts drop constraint if exists app_accounts_account_type_fkey;
alter table public.app_accounts add constraint app_accounts_account_type_fkey
  foreign key (account_type) references public.account_types(account_type) on update cascade;

alter table public.account_types enable row level security;
grant select on public.account_types to authenticated;
grant insert, update, delete on public.account_types to authenticated;
drop policy if exists account_types_select on public.account_types;
create policy account_types_select on public.account_types for select to authenticated using (true);
drop policy if exists account_types_super_write on public.account_types;
create policy account_types_super_write on public.account_types for all to authenticated
  using ((select public.is_super_admin())) with check ((select public.is_super_admin()));
drop trigger if exists account_types_set_updated_at on public.account_types;
create trigger account_types_set_updated_at before update on public.account_types
  for each row execute function public.set_updated_at();

-- 슈퍼 관리자는 슈퍼 관리자가 아닌 계정을 만들고 유형까지 바꿀 수 있음 (슈퍼 관리자 계정은 DB에서만)
grant update (account_type) on public.app_accounts to authenticated;
drop policy if exists app_accounts_super_insert on public.app_accounts;
create policy app_accounts_super_insert on public.app_accounts for insert to authenticated
  with check ((select public.is_super_admin()) and account_type <> 'super_admin');
drop policy if exists app_accounts_super_update on public.app_accounts;
create policy app_accounts_super_update on public.app_accounts for update to authenticated
  using ((select public.is_super_admin()) and account_type <> 'super_admin')
  with check ((select public.is_super_admin()) and account_type <> 'super_admin');
