/** Problemler listesinin varsayılan gizli kolonlarını (Servis, Güven, Kanıt, Ekip, Tür) kişinin
 *  "Kolonlar"dan açmış olduğu hâl. Mount'tan ÖNCE çağrılır. */
export function showAllInboxColumns(): void {
  localStorage.setItem('dt.inbox2.widths', JSON.stringify({
    sig: '', widths: {}, hv: 1, unhidden: ['service', 'confidence', 'evidence', 'team', 'kind'],
  }));
}
