// askAssignee — yeniden ata / temizle sorusu (tek metin). AssigneeCell'in rozete
// tıkla-yeniden atası ve Problemler listesinin satır ⋯ menüsü (liste şablonu K27,
// 2026-12-18) aynı soruyu sorar. null = vazgeçti; boş dizge = atamayı kaldır.
export function askAssignee(current: string): string | null {
  const v = window.prompt('Assignee (email or team name; empty = unassign):', current);
  return v === null ? null : v.trim();
}
