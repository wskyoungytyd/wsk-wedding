-- 사용자 얼굴 사진 (파일은 Tigris, DB에는 객체 키만)
alter table public.app_accounts
  add column if not exists photo_key text,
  add column if not exists photo_updated_at timestamptz;

comment on column public.app_accounts.photo_key is 'Tigris 객체 키 (accounts/<account_id>/face-<시각>.jpg). 비공개 버킷, 서명 URL로만 보여줌';

-- 본인 행의 사진 칸만 수정 가능 (다른 칸은 권한 없음)
grant update (photo_key, photo_updated_at) on public.app_accounts to authenticated;

drop policy if exists app_accounts_update_self_photo on public.app_accounts;
create policy app_accounts_update_self_photo on public.app_accounts
  for update to authenticated
  using (account_id = (select auth.uid()))
  with check (account_id = (select auth.uid()));
