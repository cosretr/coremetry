import { useEffect, useMemo, useRef, useState, FormEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { Empty } from '@/components/Spinner';
import { readState } from '@/lib/readState';
import { useAuth } from '@/components/AuthProvider';
import { Button, Chip, Field, Modal, SelectField, Stack, useConfirm } from '@/components/ui';
import { keys, useUsers, useCustomRoles, usePresencePages } from '@/lib/queries';
import { decodePagePath } from '@/lib/presencePage';
import { api, type UserRow, type CustomRole } from '@/lib/api';
import type { Role } from '@/lib/types';
import { tsLong, tsMinute, tsRel } from '@/lib/utils';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import { USER_COLS } from './usersColumns';
import { PageControls } from '@/components/coremetry/PageControls';
import { PageShell } from '@/components/coremetry/PageShell';
import { Combobox } from '@/components/Combobox';
import { MenuItem } from '@/components/ui/Menu';
import { Popover } from '@/components/ui/Popover';
import { uiT, useLang } from '@/lib/i18n';


export default function UsersPage() {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  const confirm = useConfirm();
  const { user: me } = useAuth();
  const [showNew, setShowNew] = useState(false);
  const [resetFor, setResetFor] = useState<UserRow | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  // undefined = loading, null = fetch failed — the tri-state the
  // render branches below key on. Custom-role catalog drives the
  // per-row picker — fetched alongside the user list, refreshed on
  // every change so a role added in Settings → Roles appears here
  // without a hard reload.
  const usersQ = useUsers();
  const rolesQ = useCustomRoles();
  // v0.10.2601 — online kullanıcının açık sayfası (yalnız admin; uç admin dışına 403).
  const pagesQ = usePresencePages(me?.role === 'admin');
  // Memoized so the tri-state mapping keeps a stable identity for
  // the teamOptions / filteredUsers memos below.
  const users = useMemo<UserRow[] | null | undefined>(
    () => usersQ.isPending ? undefined : usersQ.isError ? null : usersQ.data ?? [],
    [usersQ.isPending, usersQ.isError, usersQ.data]);
  const customRoles: CustomRole[] = rolesQ.data ?? [];
  const qc = useQueryClient();
  const refresh = () => {
    // keys.users.all covers both the list and the role catalog.
    qc.invalidateQueries({ queryKey: keys.users.all });
  };

  // Team filter — distinct non-empty teams from the loaded user list plus a
  // synthetic "Unassigned" bucket; free-text so admins narrow as they type.
  // v0.7.50 — hoisted ABOVE the admin-gate early return below: these hooks were
  // after it, so on a render where `me` resolves null→admin the hook count
  // changed (react-hooks/rules-of-hooks → "rendered fewer hooks" crash). Hooks
  // must run unconditionally.
  const [teamFilter, setTeamFilter] = useState('');
  const teamRef = useRef<HTMLSelectElement>(null);
  const teamOptions = useMemo(() => {
    const set = new Set<string>();
    (users ?? []).forEach(u => u.team && set.add(u.team));
    return Array.from(set).sort();
  }, [users]);
  const filteredUsers = useMemo(() => {
    if (!users) return users;
    if (!teamFilter) return users;
    if (teamFilter === '__unassigned__') {
      return users.filter(u => !u.team);
    }
    return users.filter(u => u.team === teamFilter);
  }, [users, teamFilter]);

  // v0.8.403 — header "N online" chip. Plain derivation (no hook) so
  // the admin-gate early return below can't trip rules-of-hooks.
  const onlineCount = (users ?? []).filter(u => u.online).length;

  // Shared sortable + resizable table. Hook is ABOVE the admin gate
  // (rules-of-hooks — same reason teamFilter/filteredUsers were hoisted
  // in v0.7.50).
  const dt = useDataTable<UserRow>({
    storageKey: 'users', columns: USER_COLS,
    rows: filteredUsers ?? [], initialSort: { id: 'email', dir: 'asc' },
  });
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Tri-state aynı (v0.9.865: hata ≠ boş dizin); ↻ aynı
  // refetch. Takım süzgeci her satırı elediyse (ör. "Unassigned") artık
  // sessiz boş gövde değil "eşleşme yok" + temizle.
  const rs = readState(users);
  const tableState: Omit<DataTableStateProps<UserRow>, 'dt'> =
    rs === 'loading' ? { kind: 'loading' }
    : rs === 'error' ? {
      kind: 'error', onRetry: () => void usersQ.refetch(),
      message: uiT('ui.m.couldNotReadUsersThisIs'),
    }
    : teamFilter ? { kind: 'no-match', onClearFilters: () => setTeamFilter(''), returnFocusRef: teamRef }
    : { kind: 'empty', message: uiT('ui.m.noUsersYetCreateTheFirst') };

  // Admin gate: if a viewer somehow lands here, surface a clear message
  // rather than a stack of 401s from listUsers.
  if (me && me.role !== 'admin') {
    return (
      <>
        <Topbar title={uiT('ui.m.users')} />
        <PageShell>
          <Empty icon="🔒" title={uiT('ui.m.adminAccessRequired')}>
            {uiT('ui.m.userManagementIsOnlyAvailableTo')}
          </Empty>
        </PageShell>
      </>
    );
  }

  const onDelete = async (u: UserRow) => {
    setActionError(null);
    if (!await confirm({
      title: uiT('ui.m.disableUser2'),
      body: <><b>{u.email}</b> {uiT('ui.m.willNoLongerBeAbleTo')}</>,
      confirmLabel: uiT('ui.m.disableUser3'),
      danger: true,
    })) return;
    try {
      await api.deleteUser(u.id);
      refresh();
    } catch (e) {
      setActionError(humanize(e));
    }
  };

  // v0.10.1558 — engel geri alınabilir; onay yalnız engellerken (kaldırmak
  // erişimi geri verir ama hiçbir şeyi silmez).
  const onToggleBlock = async (u: UserRow) => {
    setActionError(null);
    if (!u.blocked && !await confirm({
      title: uiT('ui.m.blockUser'),
      body: <><b>{u.email}</b> {uiT('ui.m.willNotBeAbleToSign')}</>,
      confirmLabel: uiT('ui.m.block'),
      danger: true,
    })) return;
    try {
      await (u.blocked ? api.unblockUser(u.id) : api.blockUser(u.id));
      refresh();
    } catch (e) {
      setActionError(humanize(e));
    }
  };

  return (
    <>
      <Topbar title={uiT('ui.m.users')} />
      <PageShell>
        {/* v0.10.1319 K1 — "+ New user" eylem yuvasında (sağ küme, md). */}
        <PageControls sticky
          actions={<Button variant="primary" onClick={() => setShowNew(true)}>{uiT('ui.m.newUser')}</Button>}>
          {teamOptions.length > 0 && (
            <select ref={teamRef} value={teamFilter}
              onChange={e => setTeamFilter(e.target.value)}
              title={uiT('ui.m.filterByTeamPulledFromThe')}
              style={{ minWidth: 160 }}>
              <option value="">{uiT('ui.m.allTeams')}{teamOptions.length})</option>
              <option value="__unassigned__">{uiT('ui.m.unassigned2')}</option>
              {teamOptions.map(t => <option key={t} value={t}>{t}</option>)}
            </select>
          )}
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
            {/* v0.8.403 — presence: count over ALL loaded users (not the
                team-filtered slice) so the header reads as a page-level
                "who's on Coremetry right now".
                v0.10.929 (K5) — varlık/etkinlik göstergesi, sağlık değil: nötr. */}
            {onlineCount > 0 && (
              <span className="badge b-gray"
                title={uiT('ui.m.usersWithAuthenticatedApiActivityIn')}>
                ● {onlineCount} {uiT('ui.m.online')}
              </span>
            )}
            <span style={{ color: 'var(--text3)', fontSize: 12 }}>
              {filteredUsers?.length ?? '—'}
              {teamFilter && users && filteredUsers && filteredUsers.length !== users.length
                ? ' ' + uiT('ui.m.of2', { a: users.length }) : ''} {uiT('ui.m.users2')}
            </span>
          </span>
        </PageControls>

        {actionError && (
          <div style={{
            color: 'var(--err)', fontSize: 13, marginBottom: 10,
            padding: '6px 10px', background: 'color-mix(in srgb, var(--err) 8%, transparent)',
            border: '1px solid color-mix(in srgb, var(--err) 30%, transparent)', borderRadius: 4,
          }}>
            {actionError}
          </div>
        )}

        {/* v0.9.865 (tutarlılık denetimi MT1) — `!users` null için de doğru
            olduğundan okuma hatası "No users yet / create the first user"
            oluyordu: dolu bir LDAP filosu boş kullanıcı tabanı gibi
            okunuyor, operatör var olanın üstüne kullanıcı kurmaya
            yönlendiriliyordu. v0.10.954 — durum satırı tablonun içinde. */}
        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {!users || dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(u => {
                const isMe = me?.id === u.id;
                const isOIDC = u.authProvider === 'oidc';
                return (
                  <tr key={u.id} className={users.length > 100 ? 'cv-row' : undefined}>
                    <td>
                      {/* v0.8.238 — LDAP photo avatar; initials chip
                          fallback keeps rows aligned. */}
                      {u.hasPhoto ? (
                        <img src={`/api/users/${u.id}/photo`} alt=""
                          style={{
                            width: 20, height: 20, borderRadius: '50%',
                            objectFit: 'cover', verticalAlign: 'middle', marginRight: 8,
                          }}
                          onError={e => { (e.target as HTMLImageElement).style.display = 'none'; }} />
                      ) : (
                        <span style={{
                          display: 'inline-grid', placeItems: 'center',
                          width: 20, height: 20, borderRadius: '50%',
                          background: 'var(--accent)', color: 'var(--on-accent)',
                          fontSize: 10, fontWeight: 600, textTransform: 'uppercase',
                          verticalAlign: 'middle', marginRight: 8,
                        }}>{u.email[0]}</span>
                      )}
                      {/* v0.10.1731 — kimlik hücresi detay sayfasına link (satırın
                          kendisi değil: satır içi rol/takım editörleri tıklanır). */}
                      <Link to={`/users/${encodeURIComponent(u.id)}`} style={{ fontWeight: 600 }}
                        title={uiT('ui.m.openUserDetail')}>{u.email}</Link>
                      {u.blocked && (
                        <span className="badge b-err" style={{ marginLeft: 8 }}
                          title={uiT('ui.m.cannotSignInUnblockFromThe')}>{uiT('ui.m.blocked')}</span>
                      )}
                      {isMe && (
                        <span style={{
                          marginLeft: 8, fontSize: 10, color: 'var(--text3)',
                          border: '1px solid var(--border)', borderRadius: 3,
                          padding: '1px 5px', textTransform: 'uppercase',
                        }}>{uiT('ui.m.you')}</span>
                      )}
                      {/* v0.8.266 — directory identity line: full
                          name + organization from LDAP, refreshed
                          on each directory login. */}
                      {(u.fullName || u.org) && (
                        <div style={{
                          fontSize: 11, color: 'var(--text3)', marginLeft: 28,
                          overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                        }} title={[u.fullName, u.org].filter(Boolean).join(' · ')}>
                          {[u.fullName, u.org].filter(Boolean).join(' · ')}
                        </div>
                      )}
                    </td>
                    <td>
                      <RoleEditor user={u} isMe={isMe} onChanged={refresh} />
                    </td>
                    <td>
                      <CustomRoleEditor user={u} catalog={customRoles} onChanged={refresh} />
                    </td>
                    <td>
                      <TeamEditor user={u} suggestions={teamOptions} onChanged={refresh} />
                    </td>
                    <td>
                      <span className="badge b-gray" style={{ textTransform: 'uppercase' }}>{u.authProvider || uiT('ui.m.local')}</span>
                    </td>
                    <td>
                      {/* v0.8.403 — presence. Online = authenticated API
                          activity in the last 5 min (open tabs poll, so
                          logged-in ≈ online). Stamp expires with the
                          window, so offline rows show the last relative
                          sighting only while it's still fresh, else "—". */}
                      {u.online ? (
                        <span>
                          {/* v0.10.1535 (operatör: "online user statüsü yeşildi gri oldu,
                              beğenmedim") — K5 nötr kuralına bilinçli istisna: varlık
                              (presence) yeşil (.b-online, k5HealthNeutral izin listesi). */}
                          <span className="badge b-online"
                            title={uiT('ui.m.authenticatedApiActivityInTheLast')}>
                            {uiT('ui.m.online2')}
                          </span>
                          {/* v0.10.764 — operatör: "son görülme sütunu ekle".
                              Kolon vardı ama online satır damgayı gizliyordu;
                              iki admin'in farklı "online" sayısı görmesi 5 dk
                              penceresinin neresinde olunduğuyla açıklanır —
                              damga online satırda da yazılır (tam damga title'da). */}
                          {u.lastSeenAt ? (
                            <div style={{ fontSize: 11, color: 'var(--text3)', marginTop: 2 }}
                              title={tsLong(u.lastSeenAt)}>
                              {tsRel(u.lastSeenAt)}
                            </div>
                          ) : null}
                          {pagesQ.data?.[u.id] && (
                            <Link to={pagesQ.data[u.id].page} data-testid="user-open-page"
                              style={{ display: 'block', maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: 11, fontFamily: 'var(--font-mono)', color: 'var(--text3)', marginTop: 2 }}>
                              {decodePagePath(pagesQ.data[u.id].page)}
                            </Link>
                          )}
                        </span>
                      ) : u.lastSeenAt ? (
                        <span style={{ color: 'var(--text3)', fontSize: 12 }}
                          title={tsLong(u.lastSeenAt)}>
                          {tsRel(u.lastSeenAt)}
                        </span>
                      ) : (
                        <span style={{ color: 'var(--text3)' }}
                          title={uiT('ui.m.noAuthenticatedActivitySeenOrPresence')}>—</span>
                      )}
                    </td>
                    <td>
                      {u.lastLoginAt ? (
                        <span className="mono" style={{ color: 'var(--text2)', fontSize: 12 }}
                          title={tsLong(u.lastLoginAt)}>
                          {tsRel(u.lastLoginAt)}
                        </span>
                      ) : (
                        <span style={{ color: 'var(--text3)' }}
                          title={uiT('ui.m.hasNotSignedInSinceThis')}>—</span>
                      )}
                    </td>
                    <td className="mono cell-faint" title={tsLong(u.createdAt)}>
                      {/* Saniyesiz — bir hesabın oluşturulma saniyesi
                          25px kolon genişliğine değmiyor ve o 25px
                          doğrudan taşmaya gidiyordu (v0.9.660). Tam
                          damga title'da. */}
                      {tsMinute(u.createdAt)}
                    </td>
                    <td className="col-actions">
                      <Button variant="secondary" onClick={() => setResetFor(u)}
                        disabled={isOIDC || u.blocked}
                        title={isOIDC ? uiT('ui.m.oidcUsersAuthenticateViaSsoNo')
                          : u.blocked ? uiT('ui.m.unblockFirst') : uiT('ui.m.setANewPassword')}
                        style={{ marginRight: 6 }}>
                        {uiT('ui.m.resetPassword')}
                      </Button>
                      <UserRowMenu user={u} isMe={isMe}
                        onToggleBlock={() => void onToggleBlock(u)}
                        onDelete={() => void onDelete(u)} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>

        {showNew && (
          <NewUserModal
            onClose={() => setShowNew(false)}
            onCreated={() => { setShowNew(false); refresh(); }}
          />
        )}
        {resetFor && (
          <ResetPasswordModal
            user={resetFor}
            onClose={() => setResetFor(null)}
            onDone={() => { setResetFor(null); refresh(); }}
          />
        )}
      </PageShell>
    </>
  );
}

function NewUserModal({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<'admin' | 'editor' | 'viewer'>('viewer');
  const [team, setTeam] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      await api.createUser(email.trim(), password, role, team.trim());
      onCreated();
    } catch (err) {
      setError(humanize(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={true}
      onClose={onClose}
      title={uiT('ui.m.newUser2')}
      size="sm"
      initialFocus="input[type=email]"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>{uiT('ui.m.cancel')}</Button>
          <Button variant="primary" type="submit" form="new-user-form" loading={busy}>{uiT('ui.m.create')}</Button>
        </>
      }>
      <form id="new-user-form" onSubmit={submit}>
        <Stack gap={3}>
          <Field
            label={uiT('ui.m.email2')}
            type="email"
            required
            value={email}
            onChange={e => setEmail(e.target.value)} />
          <Field
            label={uiT('ui.m.password')}
            hint="At least 6 characters."
            type="password"
            required
            minLength={6}
            value={password}
            onChange={e => setPassword(e.target.value)} />
          <SelectField
            label={uiT('ui.m.role')}
            value={role}
            onChange={e => setRole(e.target.value as 'admin' | 'editor' | 'viewer')}>
            <option value="viewer">{uiT('ui.m.viewerReadOnly')}</option>
            <option value="editor">{uiT('ui.m.editorDashboardsMonitorsAlerts')}</option>
            <option value="admin">{uiT('ui.m.adminFullAccess')}</option>
          </SelectField>
          <Field
            label={uiT('ui.m.teamOptional')}
            hint={uiT('ui.m.freeTextGroupingForTheUser')}
            value={team}
            onChange={e => setTeam(e.target.value)} />
          {error && <ErrorBox>{error}</ErrorBox>}
        </Stack>
      </form>
    </Modal>
  );
}

function ResetPasswordModal({ user, onClose, onDone }: {
  user: UserRow; onClose: () => void; onDone: () => void;
}) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      await api.resetUserPassword(user.id, password);
      onDone();
    } catch (err) {
      setError(humanize(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={true}
      onClose={onClose}
      title={uiT('ui.m.resetPassword2', { a: user.email })}
      size="sm"
      initialFocus="input[type=password]"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>{uiT('ui.m.cancel')}</Button>
          <Button variant="primary" type="submit" form="reset-pw-form" loading={busy}>{uiT('ui.m.setPassword')}</Button>
        </>
      }>
      <form id="reset-pw-form" onSubmit={submit}>
        <Stack gap={3}>
          <Field
            label="New password"
            hint="At least 6 characters."
            type="password"
            required
            minLength={6}
            value={password}
            onChange={e => setPassword(e.target.value)} />
          {error && <ErrorBox>{error}</ErrorBox>}
        </Stack>
      </form>
    </Modal>
  );
}

// ErrorBox is the inline form-level error styling — kept as a
// local helper because it's used in two places in this file and
// the global Field error slot only covers per-field errors. If a
// third caller in another page wants the same look, lift this
// to ui/.
// UserRowMenu — v0.10.1558: Engelle / Engeli kaldır + Delete taşma menüsü.
// Aksiyon kolonu üçüncü düğmeye yer bırakmıyordu (usersColumns.ts bütçesi);
// kendi hesabında menü kapalı — ikisini de sunucu zaten reddeder.
function UserRowMenu({ user, isMe, onToggleBlock, onDelete }: {
  user: UserRow;
  isMe: boolean;
  onToggleBlock: () => void;
  onDelete: () => void;
}) {
  const anchorRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const pick = (fn: () => void) => () => { setOpen(false); fn(); };
  return (
    <>
      <Button ref={anchorRef} variant="ghost" aria-haspopup="menu" aria-expanded={open}
        aria-label={uiT('ui.m.moreActionsFor', { a: user.email })}
        disabled={isMe}
        title={isMe ? uiT('ui.m.youCantBlockOrDeleteYour') : uiT('ui.m.blockOrDelete')}
        onClick={() => setOpen(o => !o)}>
        ⋯
      </Button>
      <Popover anchorRef={anchorRef} open={open} onClose={() => setOpen(false)} kind="menu"
        ariaLabel={uiT('ui.m.actionsFor', { a: user.email })} width={180}>
        <MenuItem onClick={pick(onToggleBlock)}
          title={user.blocked ? uiT('ui.m.allowSignInAgain') : uiT('ui.m.preventSignInTheAccountStays')}>
          {user.blocked ? uiT('ui.m.unblock') : uiT('ui.m.block')}
        </MenuItem>
        <MenuItem danger onClick={pick(onDelete)} title={uiT('ui.m.disableUser')}>
          {uiT('ui.m.delete')}
        </MenuItem>
      </Popover>
    </>
  );
}

function ErrorBox({ children }: { children: React.ReactNode }) {
  return (
    <div style={{
      color: 'var(--err)', fontSize: 12, marginTop: 6,
      padding: '6px 10px', background: 'color-mix(in srgb, var(--err) 8%, transparent)',
      border: '1px solid color-mix(in srgb, var(--err) 30%, transparent)', borderRadius: 4,
    }}>
      {children}
    </div>
  );
}

function humanize(err: unknown): string {
  const msg = err instanceof Error ? err.message : String(err);
  // Strip "HTTP 4xx: " prefix and try to pull a JSON {"error":"..."} body.
  const body = msg.replace(/^HTTP \d+:\s*/, '');
  try {
    const j = JSON.parse(body);
    if (j && typeof j.error === 'string') return j.error;
  } catch {}
  return body || msg;
}

// RoleEditor renders a small inline role <select> with confirm-
// on-change. The previous "static badge" UX meant admins had to
// delete + recreate a user to change a role; the typical bank
// onboarding flow is "viewer first, promote to editor / admin
// later" so this turned into a routine annoyance.
//
// Last-admin and self-edit cases are gated server-side; here we
// just surface the API error verbatim in an alert. Confirm step
// kept short so a misclick on the dropdown doesn't immediately
// silently demote someone.
export function RoleEditor({ user, isMe, onChanged }: {
  user: UserRow;
  isMe: boolean;
  onChanged: () => void;
}) {
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);

  const apply = async (next: Role) => {
    if (next === user.role) return;
    const ok = await confirm({
      title: uiT('ui.m.changeRole'),
      body: <>
        <b>{user.email}</b> — <code>{user.role}</code> → <code>{next}</code>.
        {next === 'admin'
          ? ' ' + uiT('ui.m.anAdminCanManageUsersSettings')
          : next === 'editor'
            ? ' ' + uiT('ui.m.anEditorCanManageDashboardsMonitors')
            : ' ' + uiT('ui.m.aViewerIsReadOnly')}
      </>,
      confirmLabel: uiT('ui.m.make', { a: next }),
      danger: next === 'admin',
    });
    if (!ok) return;
    setBusy(true);
    try {
      await api.setUserRole(user.id, next);
      onChanged();
    } catch (err) {
      alert(humanize(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
      <select value={user.role} disabled={busy || !!user.blocked}
        onChange={e => apply(e.target.value as Role)}
        style={{ fontSize: 11, padding: '2px 6px', minWidth: 90,
                 fontFamily: 'var(--font-mono)',
                 fontWeight: 600 }}>
        <option value="admin">admin</option>
        <option value="editor">editor</option>
        <option value="viewer">viewer</option>
      </select>
      {isMe && (
        <span style={{ fontSize: 10, color: 'var(--text3)',
                       padding: '1px 5px', borderRadius: 3,
                       border: '1px solid var(--border)' }}
              title={uiT('ui.m.youllLockYourselfOutOfThis')}>
          {uiT('ui.m.self4')}
        </span>
      )}
    </span>
  );
}

// CustomRoleEditor renders the per-user custom-role pointer. Only
// surfaces when the base role is viewer; admin/editor get a hyphen
// because custom roles cannot further restrict their access. Empty
// catalog also hides the picker — there's nothing to pick. The
// dropdown's first option is the "no custom role" sentinel; picking
// it clears the pointer server-side via api.setUserCustomRole('').
export function CustomRoleEditor({ user, catalog, onChanged }: {
  user: UserRow;
  catalog: CustomRole[];
  onChanged: () => void;
}) {
  const [busy, setBusy] = useState(false);

  if (user.role !== 'viewer') {
    return <span style={{ color: 'var(--text3)' }}>—</span>;
  }
  if (catalog.length === 0) {
    return (
      <span style={{ fontSize: 11, color: 'var(--text3)' }}
            title={uiT('ui.m.noCustomRolesDefinedYetCreate')}>
        {uiT('ui.m.noneDefined')}
      </span>
    );
  }

  const apply = async (next: string) => {
    if (next === (user.customRole ?? '')) return;
    setBusy(true);
    try {
      await api.setUserCustomRole(user.id, next);
      onChanged();
    } catch (err) {
      alert(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <select value={user.customRole ?? ''} disabled={busy || !!user.blocked}
      onChange={e => apply(e.target.value)}
      style={{ fontSize: 11, padding: '2px 6px', minWidth: 130,
               fontFamily: 'var(--font-mono)' }}
      title={uiT('ui.m.pickACustomRoleToRestrict')}>
      <option value="">{uiT('ui.m.unrestricted')}</option>
      {catalog.map(r => (
        <option key={r.name} value={r.name}>
          {r.name} ({uiT('ui.m.pagesN', { n: r.pages.length })})
        </option>
      ))}
    </select>
  );
}

// TeamEditor — inline team-label editor with autocomplete
// against existing team values. Click the chip to edit;
// commit on blur or Enter. Empty value clears the team
// (back to "Unassigned"). datalist suggestions help admins
// pick a consistent team name across users rather than
// fat-fingering variants of the same team.
export function TeamEditor({ user, suggestions, onChanged }: {
  user: UserRow;
  suggestions: string[];
  onChanged: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(user.team ?? '');
  const [busy, setBusy] = useState(false);

  // Keep value in sync if the row's team changes via another
  // path (e.g. refresh after sibling edit).
  useEffect(() => { setValue(user.team ?? ''); }, [user.team]);

  const commit = async () => {
    const next = value.trim();
    if (next === (user.team ?? '')) {
      setEditing(false);
      return;
    }
    setBusy(true);
    try {
      await api.setUserTeam(user.id, next);
      onChanged();
    } catch (err) {
      alert(humanize(err));
      setValue(user.team ?? '');
    } finally {
      setBusy(false);
      setEditing(false);
    }
  };

  if (!editing) {
    if (!user.team) {
      return (
        <Chip size="xs" className="ch-dashed" onClick={() => setEditing(true)}
          title={uiT('ui.m.assignATeam')}>
          {uiT('ui.m.assignTeam')}
        </Chip>
      );
    }
    return (
      <Chip size="xs" tone="accent" className="mono" onClick={() => setEditing(true)}
        title={uiT('ui.m.clickToEditTeam')}>
        {user.team}
      </Chip>
    );
  }

  return (
    // v0.9.1023 — native <datalist> → ev Combobox'ı. Datalist'in
    // açılır listesi TARAYICIYA bırakılmış bir sözleşmedir ve
    // tarayıcılar aynı fikirde değil (Safari'de ok tuşları listeyi
    // açmıyor bile) — yani "takımı klavyeyle seçebiliyorum" iddiası
    // operatörün tarayıcısına göre doğru ya da yanlıştı.
    // Sarmalayıcı span yalnız CSS kancası: ölçüler globals.css'te
    // `.team-edit .cb-wrap input` altında, satır yüksekliği aynı kalsın
    // diye (eski satır içi style bloğunun birebir karşılığı).
    <span className="team-edit">
      <Combobox
        value={value}
        onChange={setValue}
        options={suggestions}
        placeholder={uiT('ui.m.teamName')}
        autoFocus
        disabled={busy}
        onEnter={commit}
        // Blur'da commit + Esc'te İPTAL: eski davranışın aynısı, ama
        // artık atomun sözleşmesi (v0.9.1022). Esc önce değeri geri
        // alır, sonra düzenleme modundan çıkar — ve atom Esc'ten sonra
        // gelen blur'un commit etmesini bastırır.
        onBlurCommit={() => { void commit(); }}
        onEscape={() => { setValue(user.team ?? ''); setEditing(false); }}
      />
    </span>
  );
}
