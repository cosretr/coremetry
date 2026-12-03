package tools

// executor_peek.go — v0.10.2493 (cosre-convergence-audit C6): sohbet
// döngüsünün eşzamanlı ön-yürütmesi (api/chat_parallel_tools.go) için
// Executor'ın DEĞİŞTİRMEYEN okumaları. Call'ın sıra sözleşmesi aynen kalır;
// bunlar yalnız "Call bu çağrıda handler'a hangi baytla ulaşır / ulaşmaz"
// tahminini kurar. Hepsi koordinatör goroutine'inden çağrılır (seen haritası
// kilitsiz).

import (
	"encoding/json"
	"time"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// Budget — handler'ın zaman bütçesi (runTool ile aynı değer).
func (x *Executor) Budget() time.Duration { return x.budget }

// NormalizeArgs — Call'ın tekrar muhafızından önce uyguladığı sayı-metin
// düzeltmesi (v0.10.2201); şema yoksa argüman aynen.
func (x *Executor) NormalizeArgs(name string, args json.RawMessage) json.RawMessage {
	if sc, ok := x.schemas[name]; ok {
		args, _ = mcp.CoerceNumericArgs(sc, args)
	}
	return args
}

// WouldRepeat — bu (ad, argüman) çifti tekrar muhafızına takılır mı;
// muhafıza KAYIT YAZMAZ. v0.10.2534 — bekleyen yeniden deneme hakkı olan
// çağrı takılmaz (Call onu yürütür).
func (x *Executor) WouldRepeat(name string, args json.RawMessage) bool {
	key := RepeatCallKey(name, x.NormalizeArgs(name, args))
	return x.seen[key] && !x.retryAllowed(key)
}
