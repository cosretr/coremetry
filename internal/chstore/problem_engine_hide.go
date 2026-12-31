package chstore

// problem_engine_hide.go — Problems listesinin `on` kipindeki varsayılanı: aynı
// arızayı yeni motor pm: satırıyla anlatırken eski ailenin satırı gizlenir.
// Veri silinmez; liste sayısını söyler ve tek tıkla gösterir. Karar 1'in liste
// kısmı bu dosyada ve onu ekleyen commit'te durur, tek başına geri alınabilir.

import "strings"

// EngineOwnedScope — sayımın sahiplenilen ailelere bakışı.
type EngineOwnedScope string

const (
	EngineOwnedHide EngineOwnedScope = "hide"
	EngineOwnedOnly EngineOwnedScope = "only"
)

// engineOwnedConjunct — SAF: EngineOwnsRule'un SQL ikizi (eşitliği
// TestEngineOwnedSQLMatchesRule kanıtlar). exception-group: satırları problems
// tablosuna yazılmaz, bu yüzden burada yoktur.
func engineOwnedConjunct() (string, []any) {
	parts := []string{"rule_id IN (" + chPlaceholders(len(engineOwnedRules)) + ")"}
	args := toAnySlice(engineOwnedRules)
	for _, p := range engineOwnedPrefixes {
		parts, args = append(parts, "startsWith(rule_id, ?)"), append(args, p)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}
