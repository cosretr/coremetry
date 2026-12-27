package chstore

// exception_key.go — Explore'un "hata türü" boyutu. Tür çoğu zaman span'in
// exception OLAYINDADIR (JSON), özniteliğinde değil: düz `exception.type`
// anahtarı o kayıtlarda boş kalır. Bu anahtar Exceptions sayfasının okuduğu
// hazır kolona (ex_type) iner; kolon yoksa (dış Distributed, cluster_name boş)
// events'i açmaz, özniteliklere bakar. Düz anahtarların anlamı değişmez.

import (
	"fmt"
	"sync/atomic"
)

// ExceptionTypeKey — cluster.resolved / op_group emsali açık anahtar.
const ExceptionTypeKey = "exception.resolved"

// exColsReady — Store.hasExCols'un paket düzeyi yansıması (clusterColReady
// emsali: FilterExpr.SQL saf, Store'u görmez).
var exColsReady atomic.Bool

// exceptionTypeExpr — SAF: hata yoksa boş metin.
func exceptionTypeExpr(alias string) string {
	if exColsReady.Load() {
		return "if(" + qualCol(alias, "ex_match") + " = 1, toString(" + qualCol(alias, "ex_type") + "), '')"
	}
	attr := func(k string) string {
		return "nullIf(" + qualArr(alias, "attr_values[indexOf(attr_keys, '"+k+"')]") + ", '')"
	}
	return "coalesce(" + attr("exception.type") + ", " + attr("error.type") + ", '')"
}

// exceptionTypeFilterSQL — anahtarın süzgeci; op zaten normalize.
func exceptionTypeFilterSQL(alias, op string, vs []string) (string, []any, error) {
	if !allowedOps[op] {
		return "", nil, fmt.Errorf("invalid operator %q", op)
	}
	lhs := exceptionTypeExpr(alias)
	switch op {
	case "EXISTS":
		return "(" + lhs + " != '')", nil, nil
	case "NOT EXISTS":
		return "NOT (" + lhs + " != '')", nil, nil
	}
	return compareSQL(op, lhs, nil, "", "", vs)
}
