import { apiErrorText } from '@/lib/apiErrorText';
import { useState, type ReactNode } from 'react';
import { Link, useLocation, useParams, useSearchParams } from 'react-router';
import { navHref } from '@/lib/navHref';
import { useQueryClient } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { PageShell } from '@/components/coremetry/PageShell';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { useConfirm } from '@/components/coremetry/Confirm';
import { Badge } from '@/components/shadcn/badge';
import { Button } from '@/components/shadcn/button';
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/shadcn/tabs';
import { CopyButton } from '@/components/CopyButton';
import { useAuth } from '@/components/AuthProvider';
import { keys, useCustomRoles, useUserAudit, useUserDetail, useUserDirectory, useUserOrg, useUserAccess, useAvailablePages } from '@/lib/queries';
import { api, type UserRow } from '@/lib/api';
import type { AuditEntry, UserDetail as UserDetailT, UserDetailUser, UserDirectory, UserDirectoryCheck, UserLdapGroup, UserOrgPerson } from '@/lib/types';
import { cn } from '@/lib/cn';
import { useT, uiT, useLang } from '@/lib/i18n';
import { tsLong, tsRel } from '@/lib/utils';
import { CustomRoleEditor, RoleEditor, TeamEditor } from '../Users';
import { directoryAttributeRows, managerLabel, orgRows, userSourceLabel, userStatus, userDetailTabFromParam, withDirectoryCheck, type UserDetailTab } from './userDetailModel';

// UserDetail — v0.10.1731 (operatör onayı 2026-10-31, mockup "Kullanıcı
// detayı"): Settings › Users satırından açılan kullanıcı sayfası. Başlık
// (foto, ad + kuruluş, e-posta ⧉, dizin kullanıcı adı, rozetler, son giriş),
// "Düzenle" (Users sayfasının satır içi rol / özel rol / takım editörleri),
// sekmeler Genel Bakış · Takımlar · Değişiklikler. Sekme URL'de (?tab=,
// replace). Yalnız admin (kullanıcı kayıtları GET /api/users gibi admin'e açık).

const CARD = 'min-w-0 overflow-hidden rounded-lg border border-(--border) bg-(--bg2)';

function Card({ title, count, wide, children }: { title: string; count?: number; wide?: boolean; children: ReactNode }) {
  return (
    <section className={cn(CARD, wide && 'md:col-span-2')} aria-label={title}>
      <h2 className="m-0 flex items-center gap-2 border-b border-(--border) px-3.5 py-2.5 text-[13px] font-semibold">
        {title}
        {count !== undefined && <Badge variant="secondary">{count}</Badge>}
      </h2>
      <div className="px-3.5 py-2">{children}</div>
    </section>
  );
}

function when(ns: number | undefined): ReactNode {
  if (!ns) return null;
  return <span title={tsLong(ns)}>{tsRel(ns)} · {tsLong(ns)}</span>;
}

function Avatar({ u }: { u: UserDetailUser }) {
  const initials = (u.fullName || u.email).split(/[\s@.]+/).filter(Boolean).slice(0, 2).map(p => p[0]).join('');
  if (u.hasPhoto) {
    return <img src={`/api/users/${encodeURIComponent(u.id)}/photo`} alt="" className="size-14 shrink-0 rounded-full object-cover" />;
  }
  return (
    <span aria-hidden="true"
      className="grid size-14 shrink-0 place-items-center rounded-full bg-(--bg3) text-base font-semibold uppercase text-(--text2)">
      {initials}
    </span>
  );
}

// v0.10.1733 — Dizin (AD) sekmesi: sekme açılınca (Radix içeriği yalnız etkin
// sekmede bağlar) servis hesabıyla okunan ham öznitelikler.
function DirectoryTab({ id }: { id: string }) {
  const q = useUserDirectory(id, true);
  if (q.isPending) return <Spinner label={uiT('ui.m.readingDirectory')} />;
  if (q.isError) {
    return (
      <Empty icon="⚠" title={uiT('ui.m.couldNotReadDirectory')}
        action={<Button variant="outline" size="sm" onClick={() => void q.refetch()}>{uiT('ui.m.retry2')}</Button>}>
        {apiErrorText(q.error)}
      </Empty>
    );
  }
  const rows = directoryAttributeRows(q.data.attributes ?? {});
  return (
    <Card title={uiT('ui.m.directoryAttributes')} count={rows.length}>
      <p className="mt-0 mb-2 text-xs text-(--text3)">
        {uiT('ui.m.rawValuesReadWithTheService')} <span className="font-mono">{q.data.dn}</span>
      </p>
      <KeyValue labelWidth="wide" items={rows.map(r => ({ id: r.k, k: r.k, v: r.v, mono: true }))} />
    </Card>
  );
}

const SCOPE_TEXT: Record<'all' | 'viewer', string> = {
  get all() { return uiT('ui.m.udScopeAll'); },
  get viewer() { return uiT('ui.m.udScopeViewer'); },
};

// v0.10.1734 — Yetkiler sekmesi: rolün çözülmüş hâli. Özel rollü viewer'da
// sayfa listesi, etiketler sayfa kataloğundan (/api/admin/pages).
function PermissionsTab({ id }: { id: string }) {
  const q = useUserAccess(id, true);
  const perms = q.data?.permissions;
  const pagesQ = useAvailablePages(perms?.scope === 'pages');
  const t = useT();
  if (q.isPending) return <Spinner label={uiT('ui.m.readingPermissions')} />;
  if (q.isError) {
    return (
      <Empty icon="⚠" title={uiT('ui.m.couldNotReadPermissions')}
        action={<Button variant="outline" size="sm" onClick={() => void q.refetch()}>{uiT('ui.m.retry2')}</Button>}>
        {apiErrorText(q.error)}
      </Empty>
    );
  }
  const p = q.data.permissions;
  const labelOf = new Map((pagesQ.data ?? []).map(x => [x.id, t(x.label)]));
  return (
    <Card title={uiT('ui.m.permissions')} count={p.scope === 'pages' ? p.pages.length : undefined}>
      <div className="flex flex-col gap-2 py-1.5 text-[13px]">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge variant="secondary" className="font-mono">{p.role}</Badge>
          {p.customRole && <Badge variant="outline">{p.customRole}</Badge>}
        </div>
        {(p.scope === 'all' || p.scope === 'viewer') && <p className="m-0 text-(--text2)">{SCOPE_TEXT[p.scope]}</p>}
        {p.scope === 'missing' && (
          <p className="m-0 text-(--warn)">
            {uiT('ui.m.customRole')} <b>{p.customRole}</b> {uiT('ui.m.isNotInTheCatalogIt')}
          </p>
        )}
        {p.scope === 'pages' && (p.pages.length === 0
          ? <p className="m-0 text-(--text2)">{uiT('ui.m.thisCustomRoleAllowsNoPages')}</p>
          : (
            <>
              <p className="m-0 text-(--text2)">{uiT('ui.m.onlyThesePagesReadOnly')}</p>
              <ul className="m-0 flex list-none flex-wrap gap-1.5 p-0">
                {p.pages.map(pg => (
                  <li key={pg}><Badge variant="outline" title={pg}>{labelOf.get(pg) ?? pg}</Badge></li>
                ))}
              </ul>
            </>
          ))}
      </div>
    </Card>
  );
}

// v0.10.1734 — Bildirimler sekmesi. Kişi başına abonelik yok: bu kullanıcıya
// ulaşan e-posta kanalları + ekip yönlendirme yolları gösterilir.
function NotificationsTab({ id }: { id: string }) {
  const q = useUserAccess(id, true);
  if (q.isPending) return <Spinner label={uiT('ui.m.readingNotificationRoutes')} />;
  if (q.isError) {
    return (
      <Empty icon="⚠" title={uiT('ui.m.couldNotReadNotificationRoutes')}
        action={<Button variant="outline" size="sm" onClick={() => void q.refetch()}>{uiT('ui.m.retry2')}</Button>}>
        {apiErrorText(q.error)}
      </Empty>
    );
  }
  const n = q.data.notifications;
  return (
    <div className="flex flex-col gap-3.5">
      <p className="m-0 text-[13px] text-(--text2)">
        {uiT('ui.m.coremetryHasNoPerPersonNotification')}
      </p>
      <Card title={uiT('ui.m.eMailChannels')} count={n.channels.length}>
        {n.channels.length === 0
          ? <p className="my-1.5 text-[13px] text-(--text2)">{uiT('ui.m.notInTheRecipientListOf')}</p>
          : <KeyValue items={n.channels.map(c => ({
            id: c.id, k: c.name,
            v: `${c.enabled ? 'etkin' : 'kapalı'}${c.minSeverity ? ` · en az ${c.minSeverity}` : ''}`,
          }))} />}
      </Card>
      <Card title={uiT('ui.m.teamRouting')} count={n.teamRoutes.length}>
        {!n.teamRoutingEnabled && (
          <p className="mt-1.5 mb-1 text-[13px] text-(--warn)">{uiT('ui.m.teamRoutingMailIsOffThe')}</p>
        )}
        {n.teamRoutes.length === 0
          ? <p className="my-1.5 text-[13px] text-(--text2)">{uiT('ui.m.thePrimaryTeamHasNoAddress')}</p>
          : <KeyValue items={n.teamRoutes.map(r => ({
            id: r.team, k: r.team,
            v: <>{r.addresses.join(', ') || '—'} <Badge variant="outline">{r.direct ? uiT('ui.m.inTheAddressList') : uiT('ui.m.primaryTeam')}</Badge></>,
          }))} />}
      </Card>
    </div>
  );
}

const ORG_INDENT = ['pl-0', 'pl-4', 'pl-8', 'pl-12', 'pl-16', 'pl-20'];

function OrgName({ p }: { p: UserOrgPerson }) {
  return p.accountId
    ? <Link to={`/users/${encodeURIComponent(p.accountId)}`} title={uiT('ui.m.openCoremetryAccount')}>{p.name}</Link>
    : <span>{p.name}</span>;
}

// v0.10.1733 — Organizasyon kartı: yönetici zinciri (≤4 üst) + doğrudan
// bağlılar (≤50). Kapalı başlar; "Göster" ile LDAP'tan okunur (10 dk sunucu
// önbelleği). Coremetry hesabı olan adlar o hesabın detayına link.
function OrgCard({ id }: { id: string }) {
  const [open, setOpen] = useState(false);
  const q = useUserOrg(id, open);
  let body: ReactNode;
  if (!open) {
    body = (
      <div className="flex flex-wrap items-center gap-2 py-1.5 text-[13px] text-(--text2)">
        {uiT('ui.m.theManagerChainAndDirectReports')}
        <Button variant="outline" size="sm" onClick={() => setOpen(true)}>{uiT('ui.m.showOrganization')}</Button>
      </div>
    );
  } else if (q.isPending) {
    body = <Spinner label={uiT('ui.m.readingOrganization')} />;
  } else if (q.isError) {
    body = (
      <Empty compact icon="⚠" title={uiT('ui.m.couldNotReadOrganization')}
        action={<Button variant="outline" size="sm" onClick={() => void q.refetch()}>{uiT('ui.m.retry2')}</Button>}>
        {apiErrorText(q.error)}
      </Empty>
    );
  } else {
    const rows = orgRows(q.data);
    body = (
      <>
        <ol className="m-0 flex list-none flex-col p-0 py-1 text-[13px]">
          {rows.map(r => (
            <li key={`${r.role}:${r.p.dn}`}
              className={cn('flex items-center gap-2 py-1', ORG_INDENT[Math.min(r.depth, ORG_INDENT.length - 1)], r.role === 'self' && 'font-semibold')}>
              <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', r.role === 'self' ? 'bg-(--text)' : 'bg-(--border)')} />
              <OrgName p={r.p} />
              <span className="font-normal text-(--text3)">
                {[r.p.title, r.p.employeeId].filter(Boolean).join(' · ')}
              </span>
              {!!r.p.otherAccounts?.length && (
                <span className="text-xs font-normal text-(--text3)" title={r.p.otherAccounts.join('\n')}>
                  {uiT('ui.m.orgMoreAccounts', { n: r.p.otherAccounts.length })}
                </span>
              )}
            </li>
          ))}
        </ol>
        {q.data.reports.length === 0 && <p className="m-0 pb-1 text-xs text-(--text3)">{uiT('ui.m.noDirectReports')}</p>}
        {q.data.reportsTruncated && <p className="m-0 pb-1 text-xs text-(--text3)">{uiT('ui.m.showingTheFirst50DirectReports')}</p>}
        {q.data.chainError && <p className="m-0 pb-1 text-xs text-(--warn)">{uiT('ui.m.chainStopped')} {q.data.chainError}</p>}
      </>
    );
  }
  return <Card title={uiT('ui.m.organization')} wide>{body}</Card>;
}

// v0.10.1733 — "AD ile denetle" sonucu: alan alan önce → sonra.
function CheckResult({ r, onClose }: { r: UserDirectoryCheck; onClose: () => void }) {
  return (
    <Card title={uiT('ui.m.adCheckResult')} count={r.diff.length}>
      {r.diff.length === 0 ? (
        <p className="my-1.5 text-[13px] text-(--text2)">{uiT('ui.m.noDifferenceTheRecordMatchesThe')}</p>
      ) : (
        <>
          <p className="mt-1 mb-2 text-xs text-(--text3)">{uiT('ui.m.recordRefreshedFromTheDirectoryRole')}</p>
          <KeyValue items={r.diff.map(d => ({ id: d.field, k: d.label, v: `${d.before || '—'} → ${d.after || '—'}` }))} />
        </>
      )}
      {!r.directoryStored && (
        <p role="alert" className="my-1.5 text-[13px] text-(--warn)">
          {uiT('ui.m.directoryAttributesWereReadButCould')}
        </p>
      )}
      <div className="py-1.5"><Button variant="ghost" size="sm" onClick={onClose}>{uiT('ui.m.close')}</Button></div>
    </Card>
  );
}

const GROUP_COLS: ColumnDef<UserLdapGroup>[] = [
  { id: 'cn', label: 'Grup', sortValue: g => g.cn, naturalDir: 'asc', width: 240 },
  { id: 'dn', label: 'DN', sortValue: g => g.dn, naturalDir: 'asc', flex: true, mono: true },
];

const AUDIT_COLS: ColumnDef<AuditEntry>[] = [
  { id: 'time', label: 'Zaman', sortValue: e => e.time, numeric: true, width: 170 },
  { id: 'action', label: 'İşlem', sortValue: e => e.action, naturalDir: 'asc', width: 190, keepWidth: true, mono: true },
  { id: 'actor', label: 'Yapan', sortValue: e => e.actorEmail, naturalDir: 'asc', width: 220 },
  { id: 'details', label: 'Ayrıntı', sortValue: e => e.details, flex: true, mono: true, tone: () => 'muted' },
];

export default function UserDetailPage() {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  const { id = '' } = useParams();
  const { user: me } = useAuth();
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const tab = userDetailTabFromParam(searchParams.get('tab'));
  const setTab = (t: UserDetailTab) => setSearchParams(prev => {
    const p = new URLSearchParams(prev);
    if (t === 'overview') p.delete('tab'); else p.set('tab', t);
    return p;
  }, { replace: true });

  const q = useUserDetail(id);
  const audit = useUserAudit(id, tab === 'changes');
  const rolesQ = useCustomRoles();
  const qc = useQueryClient();
  const confirm = useConfirm();
  const [editing, setEditing] = useState(false);
  const [lockBusy, setLockBusy] = useState(false);
  const [lockErr, setLockErr] = useState<string | null>(null);
  const [check, setCheck] = useState<UserDirectoryCheck | null>(null);
  const [checkBusy, setCheckBusy] = useState(false);
  const [checkErr, setCheckErr] = useState<string | null>(null);
  const refresh = () => { void qc.invalidateQueries({ queryKey: keys.users.all }); };

  if (me && me.role !== 'admin') {
    return (
      <>
        <Topbar title={uiT('ui.m.userDetail')} />
        <PageShell>
          <Empty icon="🔒" title={uiT('ui.m.adminAccessRequired2')}>{uiT('ui.m.userRecordsAreVisibleToAdmins')}</Empty>
        </PageShell>
      </>
    );
  }

  const back = <Link to={navHref('/users', location.search)} className="text-xs text-(--text3) hover:underline">← Users</Link>;
  if (q.isPending) {
    return <><Topbar title={uiT('ui.m.userDetail')} /><PageShell>{back}<Spinner label={uiT('ui.m.loadingUser')} /></PageShell></>;
  }
  if (q.isError || !q.data) {
    const notFound = q.error instanceof Error && /\b404\b/.test(q.error.message);
    return (
      <>
        <Topbar title={uiT('ui.m.userDetail')} />
        <PageShell>
          {back}
          <Empty icon={notFound ? '∅' : '⚠'} title={notFound ? uiT('ui.m.userNotFound') : uiT('ui.m.couldNotReadUser')}
            action={notFound ? undefined : <Button variant="outline" size="sm" onClick={() => void q.refetch()}>{uiT('ui.m.retry2')}</Button>}>
            {notFound ? uiT('ui.m.theAccountWasDeletedOrThe') : uiT('ui.m.thisIsAReadErrorThe')}
          </Empty>
        </PageShell>
      </>
    );
  }

  const { user: u, groups, groupSyncEnabled, groupsSyncedAt, online, lastSeenAt } = q.data;
  const row: UserRow = u;
  const isMe = me?.id === u.id;
  const st = userStatus(u);
  const isLdap = u.authProvider === 'ldap';
  const dir: UserDirectory = u.directory ?? {};
  const teamCount = groups.length + (u.team ? 1 : 0);
  const teamSuggestions = Array.from(new Set(
    (qc.getQueryData<UserRow[]>(keys.users.list) ?? []).map(x => x.team).filter(Boolean))).sort();

  const unlock = async () => {
    setLockErr(null);
    if (!await confirm({
      title: uiT('ui.m.returnTheRoleToAd'),
      body: <>{uiT('ui.m.theLockIsRemoved')} <b>{u.email}</b> {uiT('ui.m.getsTheRoleFromTheAd')} <code>{u.role}</code> {uiT('ui.m.stays')}</>,
      confirmLabel: uiT('ui.m.removeLock'),
    })) return;
    setLockBusy(true);
    try {
      await api.clearUserRoleLock(u.id);
      refresh();
    } catch (e) {
      setLockErr(apiErrorText(e));
    } finally {
      setLockBusy(false);
    }
  };

  const runCheck = async () => {
    setCheckErr(null);
    setCheckBusy(true);
    try {
      const r = await api.checkUserDirectory(u.id);
      setCheck(r);
      // v0.10.1741 — kartlar yazılan satırı hemen gösterir, sonra tazelenir.
      qc.setQueryData<UserDetailT>(keys.users.detail(u.id), old => withDirectoryCheck(old, r));
      if (r.written) refresh();
    } catch (e) {
      setCheckErr(apiErrorText(e));
    } finally {
      setCheckBusy(false);
    }
  };

  const groupsState: DataTableStateInput<UserLdapGroup> = groupSyncEnabled
    ? { kind: 'empty', message: uiT('ui.m.thisUserIsNotAMember') }
    : { kind: 'empty', message: uiT('ui.m.ldapGroupSyncIsOffSettings') };
  const auditState: DataTableStateInput<AuditEntry> = audit.isPending ? { kind: 'loading' }
    : audit.isError ? { kind: 'error', message: uiT('ui.m.couldNotReadTheChangeLog'), onRetry: () => void audit.refetch() }
    : { kind: 'empty', message: uiT('ui.m.noChangesToThisUserIn') };

  return (
    <>
      <Topbar title={uiT('ui.m.userDetail')} />
      <PageShell>
        <div className="flex flex-col gap-3.5">
          {back}
          <header className="flex flex-wrap items-start gap-3.5">
            <Avatar u={u} />
            <div className="flex min-w-[220px] flex-1 flex-col gap-1.5">
              <h1 className="m-0 text-lg font-semibold">
                {u.fullName || u.email}{u.org ? <span className="font-normal text-(--text2)"> ({u.org})</span> : null}
              </h1>
              <div className="flex flex-wrap items-center gap-2 text-[13px] text-(--text2)">
                {u.directory?.employeeId && <>
                  <span className="font-mono font-medium text-(--text)" title={uiT('ui.m.employeeNo')}>{u.directory.employeeId}</span>
                  <CopyButton value={u.directory.employeeId} title={uiT('ui.m.copyEmployeeNo')} copiedTitle={uiT('ui.m.udCopied')} />·
                </>}
                <span>{u.email}</span><CopyButton value={u.email} title={uiT('ui.m.copyEMail')} copiedTitle={uiT('ui.m.udCopied')} />
                {u.ldapUsername && <span className="font-mono text-(--text)" title={uiT('ui.m.directoryUsername')}>{u.ldapUsername}</span>}
              </div>
              <div className="flex flex-wrap gap-1.5">
                <Badge variant="secondary" className="font-mono">{u.role}</Badge>
                {u.customRole && <Badge variant="outline" title={uiT('ui.m.customRole')}>{u.customRole}</Badge>}
                {u.directory?.title && <Badge variant="outline" title={uiT('ui.m.titleDirectory')}>{u.directory.title}</Badge>}
                <StatusBadge status={st.status}>{st.label}</StatusBadge>
                <Badge variant="outline">{userSourceLabel(u.authProvider)}</Badge>
                {u.roleLocked && <StatusBadge status="warn" title={uiT('ui.m.roleSetByHandLdapSign')}>{uiT('ui.m.roleLocked')}</StatusBadge>}
                {isMe && <Badge variant="outline">{uiT('ui.m.you')}</Badge>}
                {/* v0.10.1735 — varlık; yeşil = Users "online" rozetinin operatör istisnası (v0.10.1535). */}
                {online && lastSeenAt ? (
                  <span className="badge b-online" title={uiT('ui.m.lastAuthenticatedRequest', { a: tsLong(lastSeenAt) })}>
                    {uiT('ui.m.onlineLastRequest')} {tsRel(lastSeenAt)}
                  </span>
                ) : null}
              </div>
              <div className="text-[13px] text-(--text2)">
                {uiT('ui.m.lastSignIn')} {u.lastLoginAt ? <>{tsRel(u.lastLoginAt)} · {tsLong(u.lastLoginAt)}</> : uiT('ui.m.never')}
                {!online && lastSeenAt ? <> {uiT('ui.m.lastSeen')} <span title={tsLong(lastSeenAt)}>{tsRel(lastSeenAt)}</span></> : null}
              </div>
            </div>
            <div className="flex gap-2 self-start">
              {isLdap && (
                <Button variant="outline" loading={checkBusy} onClick={() => void runCheck()}
                  title={uiT('ui.m.readTheUserFromTheDirectory')}>
                  {uiT('ui.m.checkAgainstAd')}
                </Button>
              )}
              <Button variant={editing ? 'default' : 'outline'} onClick={() => setEditing(e => !e)}
                aria-pressed={editing}>{editing ? uiT('ui.m.done2') : uiT('ui.m.edit2')}</Button>
            </div>
          </header>

          {checkErr && <p role="alert" className="m-0 text-[13px] text-(--err)">{uiT('ui.m.adCheckFailed')} {checkErr}</p>}
          {check && <CheckResult r={check} onClose={() => setCheck(null)} />}

          <Tabs value={tab} onValueChange={v => setTab(userDetailTabFromParam(v))}>
            <TabsList variant="line" aria-label={uiT('ui.m.userTabs')} className="mb-3">
              <TabsTrigger value="overview">{uiT('ui.m.overview')}</TabsTrigger>
              <TabsTrigger value="teams">{uiT('ui.m.teams')} <Badge variant="secondary">{teamCount}</Badge></TabsTrigger>
              <TabsTrigger value="notifications">{uiT('ui.m.notifications')}</TabsTrigger>
              <TabsTrigger value="permissions">{uiT('ui.m.permissions')}</TabsTrigger>
              <TabsTrigger value="changes">
                {uiT('ui.m.changes')}{audit.data ? <Badge variant="secondary">{audit.data.length}</Badge> : null}
              </TabsTrigger>
              {isLdap && <TabsTrigger value="directory">{uiT('ui.m.directoryAd')}</TabsTrigger>}
            </TabsList>

            <TabsContent value="overview">
              <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
                <Card title={uiT('ui.m.accountAndSession')}>
                  <KeyValue items={[
                    { k: uiT('ui.m.udStatus'), v: st.label },
                    { k: uiT('ui.m.udSource'), v: userSourceLabel(u.authProvider) },
                    { k: uiT('ui.m.udRole'), v: editing ? <RoleEditor user={row} isMe={isMe} onChanged={refresh} /> : u.role, mono: !editing },
                    { k: uiT('ui.m.udCustomRole'), v: editing ? <CustomRoleEditor user={row} catalog={rolesQ.data ?? []} onChanged={refresh} /> : u.customRole },
                    { k: uiT('ui.m.udLastLogin'), v: when(u.lastLoginAt) },
                    { k: uiT('ui.m.udLastReq'), v: when(lastSeenAt), title: uiT('ui.m.lastAuthenticatedApiRequestPresenceStamp') },
                    { k: uiT('ui.m.udCreated'), v: u.createdAt ? tsLong(u.createdAt) : null },
                    { k: uiT('ui.m.udDirUser'), v: u.ldapUsername, mono: true },
                  ]} />
                </Card>
                <Card title={uiT('ui.m.contact')}>
                  <KeyValue items={[
                    { k: uiT('ui.m.udEmail'), v: u.email, actions: <CopyButton value={u.email} title={uiT('ui.m.copyEMail')} copiedTitle={uiT('ui.m.udCopied')} /> },
                    ...(isLdap ? [
                      { k: uiT('ui.m.udEmpNo'), v: dir.employeeId, mono: true,
                        actions: dir.employeeId ? <CopyButton value={dir.employeeId} title={uiT('ui.m.copyEmployeeNo')} copiedTitle={uiT('ui.m.udCopied')} /> : undefined },
                      { k: uiT('ui.m.udPhone'), v: dir.mobile, mono: true },
                      { k: uiT('ui.m.udOffice'), v: dir.office },
                    ] : []),
                  ]} />
                </Card>
                {isLdap && (
                  <Card title={uiT('ui.m.locksAndAdExceptions')} count={u.roleLocked ? 1 : 0}>
                    {u.roleLocked ? (
                      <div className="flex flex-col items-start gap-2 py-1.5 text-[13px]">
                        <StatusBadge status="warn">{uiT('ui.m.roleLocked')}</StatusBadge>
                        <p className="m-0 text-(--text2)">
                          {uiT('ui.m.systemRoleSetByHandTo')} <b className="font-mono">{u.role}</b> {uiT('ui.m.theAdGroupMappingDoesNot')}
                        </p>
                        <Button variant="outline" size="sm" loading={lockBusy} onClick={() => void unlock()}>
                          {uiT('ui.m.returnRoleToAd')}
                        </Button>
                        {lockErr && <p role="alert" className="m-0 text-(--err)">{lockErr}</p>}
                      </div>
                    ) : (
                      <p className="my-1.5 text-[13px] text-(--text2)">
                        {uiT('ui.m.noLockTheRoleIsRefreshed')}
                      </p>
                    )}
                  </Card>
                )}
                <Card title={uiT('ui.m.organization2')}>
                  <KeyValue items={[
                    { k: uiT('ui.m.udPrimaryTeam'), v: editing ? <TeamEditor user={row} suggestions={teamSuggestions} onChanged={refresh} /> : u.team, mono: !editing },
                    { k: uiT('ui.m.udOrg'), v: u.org },
                    ...(isLdap ? [
                      { k: uiT('ui.m.udTitle'), v: dir.title },
                      { k: uiT('ui.m.udDept'), v: dir.department },
                      { k: uiT('ui.m.udDivision'), v: dir.division },
                      ...(dir.level ? [{ k: uiT('ui.m.udLevel'), v: dir.level }] : []),
                      { k: uiT('ui.m.udManager'), v: managerLabel(q.data.manager, dir) },
                    ] : []),
                  ]} />
                </Card>
                {isLdap && <OrgCard id={u.id} />}
              </div>
            </TabsContent>

            <TabsContent value="teams">
              <div className="flex flex-col gap-3.5">
                <Card title={uiT('ui.m.primaryTeam2')}>
                  <KeyValue items={[{ k: uiT('ui.m.udTeam'), v: u.team, mono: true, title: isLdap ? uiT('ui.m.refreshedFromTheDirectorysDepartmentFiel') : undefined }]} />
                </Card>
                <Card title={uiT('ui.m.ldapGroups')} count={groups.length}>
                  {groupsSyncedAt ? (
                    <p className="mt-0 mb-2 text-xs text-(--text3)">{uiT('ui.m.lastGroupSync')} {tsRel(groupsSyncedAt)} · {tsLong(groupsSyncedAt)}</p>
                  ) : null}
                  <DataTable<UserLdapGroup> storageKey="user-detail-groups" columns={GROUP_COLS} rows={groups}
                    sort={{ initial: { id: 'cn', dir: 'asc' } }} getRowKey={g => g.dn} state={groupsState} />
                </Card>
              </div>
            </TabsContent>

            {isLdap && (
              <TabsContent value="directory">
                <DirectoryTab id={u.id} />
              </TabsContent>
            )}

            <TabsContent value="notifications">
              <NotificationsTab id={u.id} />
            </TabsContent>
            <TabsContent value="permissions">
              <PermissionsTab id={u.id} />
            </TabsContent>

            <TabsContent value="changes">
              <Card title={uiT('ui.m.changesToThisUser')}>
                <p className="mt-0 mb-2 text-xs text-(--text3)">{uiT('ui.m.auditLogLastYearNewestFirst')}</p>
                <DataTable<AuditEntry> storageKey="user-detail-audit" columns={AUDIT_COLS} rows={audit.data ?? []}
                  sort={{ initial: { id: 'time', dir: 'desc' } }} getRowKey={e => e.id} state={auditState}
                  renderCell={(e, col) => col.id === 'time' ? <span title={tsLong(e.time)}>{tsLong(e.time)}</span>
                    : col.id === 'actor' ? (e.actorEmail || e.actorId)
                    : col.id === 'action' ? e.action : e.details} />
              </Card>
            </TabsContent>
          </Tabs>
        </div>
      </PageShell>
    </>
  );
}
