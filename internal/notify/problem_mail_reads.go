package notify

// problem_mail_reads.go — Problem e-postasının ek okumaları: en çok hata veren
// işlem, en sık hata, örnek trace ve sorundan önceki yayın.
//
// Yalnız mail gerçekten gönderilecekken (sendEmail, SMTP ve alıcı
// kontrolünden sonra) ve açılış, yeniden başlama ya da çözülmede okunur.
// Hepsi paralel, toplam en çok mailReadsMax; hata ya da süre aşımı yalnız o
// satırı düşürür. Bir bildirimin bütün alıcıları ve kanalları için BİR kez
// okunur (alertView.mailOnce).

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	mailReadsMax = 3 * time.Second
	// mailReadSpan — okunan pencerenin tavanı (ham span okuması var). Kapanan
	// sorunda başı, süren sorunda son bir saati okunur.
	mailReadSpan   = time.Hour
	mailReadLead   = 5 * time.Minute  // dedektör sorunu başladıktan sonra görür
	mailDeployLook = 30 * time.Minute // Problem listesiyle aynı (problemDeployLookback)
)

// mailExtras — okunabilenler; okunamayan alan boş kalır.
type mailExtras struct {
	TopOp      string
	TopOpShare float64 // servisteki hatalar içindeki payı, yüzde; 0 = bilinmiyor
	ErrType    string
	ErrMessage string
	TraceID    string
	Deploy     *chstore.RecentDeploy
	Chart      *drawnChart // nil = grafik yok
}

// mailStore — okuyucular (chstore.Store; testte sahte).
type mailStore interface {
	TopErrorOperations(ctx context.Context, service string, from, to time.Time, limit int) ([]chstore.ErrorRank, error)
	TopErrorServices(ctx context.Context, from, to time.Time, services []string, limit int) ([]chstore.ErrorRank, error)
	ServiceErrorExceptionTypes(ctx context.Context, service string, from, to time.Time) ([]chstore.ExceptionTypeCount, bool, error)
	NewestExceptionGroupsByType(ctx context.Context, service string, types []string, since time.Time) (map[string]chstore.ExceptionTypeGroup, error)
	FindExemplarRollup(ctx context.Context, req chstore.ExemplarReq) (*chstore.Exemplar, error)
	EnrichProblemsWithDeploys(ctx context.Context, problems []chstore.Problem, lookback time.Duration) []chstore.Problem
}

// mailReadWindow — SAF: okunacak pencere.
func mailReadWindow(p chstore.Problem, now time.Time) (from, to time.Time, ok bool) {
	if p.StartedAt <= 0 {
		return from, to, false
	}
	from, to = time.Unix(0, p.StartedAt).Add(-mailReadLead), now
	closed := p.ResolvedAt != nil && *p.ResolvedAt > p.StartedAt
	if closed {
		to = time.Unix(0, *p.ResolvedAt)
	}
	if to.Sub(from) > mailReadSpan {
		if closed {
			to = from.Add(mailReadSpan)
		} else {
			from = to.Add(-mailReadSpan)
		}
	}
	return from, to, to.After(from)
}

// mailExtrasFor — bu bildirimin ek satırları; ikinci çağrı aynı sonucu döner.
func (n *Notifier) mailExtrasFor(ctx context.Context, v *alertView, p chstore.Problem) mailExtras {
	v.mailOnce.Do(func() {
		src := n.mailSrc
		if src == nil && n.store != nil {
			src = n.store
		}
		if v.Life == LifeUpdate || v.Life == LifeUnmeasured {
			return
		}
		// Çağıranın iptali öteki alıcıların satırlarını düşürmesin.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailReadsMax)
		defer cancel()
		if !serviceScoped(v.Std, p) {
			src = nil
		}
		var chart MailChartReader
		if r := n.mailChart.Load(); r != nil {
			chart = *r
		}
		v.mailExtras = readMailExtras(rctx, src, chart, v, p)
	})
	return v.mailExtras
}

// readMailExtras — paralel okuma. Süre dolunca gelmiş olanlarla döner; geç
// kalan okuma ctx'iyle birlikte biter, sonucu kullanılmaz.
func readMailExtras(ctx context.Context, src mailStore, chart MailChartReader, v *alertView, p chstore.Problem) (x mailExtras) {
	from, to, ok := mailReadWindow(p, v.Now)
	if !ok || src == nil && chart == nil {
		return mailExtras{}
	}
	isErr := src != nil && errorProblem(v.Std, p)
	_, slow := mailSlow(v.Std, p)
	slow = slow && src != nil && !errorProblem(v.Std, p)
	var reads []func() func(*mailExtras)
	if isErr {
		reads = append(reads, func() func(*mailExtras) {
			ops, err := src.TopErrorOperations(ctx, p.Service, from, to, 1)
			if err != nil || len(ops) == 0 || ops[0].Errors == 0 || strings.TrimSpace(ops[0].Name) == "" {
				return nil
			}
			share := 0.0
			if all, err := src.TopErrorServices(ctx, from, to, []string{p.Service}, 1); err == nil && len(all) == 1 && all[0].Errors >= ops[0].Errors {
				share = float64(ops[0].Errors) / float64(all[0].Errors) * 100
			}
			return func(x *mailExtras) { x.TopOp, x.TopOpShare = ops[0].Name, share }
		}, func() func(*mailExtras) {
			types, truncated, err := src.ServiceErrorExceptionTypes(ctx, p.Service, from, to)
			if err != nil || truncated { // eksik listede "en sık" söylenemez
				return nil
			}
			var top chstore.ExceptionTypeCount
			for _, t := range types {
				if t.Type != "" && t.Count > top.Count {
					top = t
				}
			}
			if top.Count == 0 {
				return nil
			}
			msg := ""
			if g, err := src.NewestExceptionGroupsByType(ctx, p.Service, []string{top.Type}, from); err == nil {
				msg = g[top.Type].Message
			}
			return func(x *mailExtras) { x.ErrType, x.ErrMessage = top.Type, msg }
		})
	}
	if isErr || slow {
		kind := chstore.ExemplarError
		if slow {
			kind = chstore.ExemplarSlow
		}
		reads = append(reads, func() func(*mailExtras) {
			e, err := src.FindExemplarRollup(ctx, chstore.ExemplarReq{Service: p.Service, From: from, To: to, Kind: kind})
			if err != nil || e == nil {
				return nil
			}
			return func(x *mailExtras) { x.TraceID = e.TraceID }
		})
	}
	if p.RecentDeploy == nil && src != nil {
		reads = append(reads, func() func(*mailExtras) {
			got := src.EnrichProblemsWithDeploys(ctx, []chstore.Problem{p}, mailDeployLook)
			if len(got) != 1 || got[0].RecentDeploy == nil {
				return nil
			}
			return func(x *mailExtras) { x.Deploy = got[0].RecentDeploy }
		})
	}

	var c MailChart
	cFrom, cTo, cOK := mailChartWindow(p, v.Now)
	if chart != nil && cOK {
		reads = append(reads, func() func(*mailExtras) {
			got, ok := chart(ctx, p, cFrom, cTo)
			if !ok {
				return nil
			}
			return func(*mailExtras) { c = got }
		})
	}

	done := make(chan func(*mailExtras), len(reads))
	for _, r := range reads {
		go func() { done <- r() }()
	}
	// Çizim okumalardan sonra: sürüm çizgisi de bu okumalardan gelir.
	defer func() {
		dep := x.Deploy
		if p.RecentDeploy != nil {
			dep = p.RecentDeploy
		}
		x.Chart = drawMailChart(c, p, dep, cFrom, cTo, v.Now)
	}()
	for range reads {
		select {
		case set := <-done:
			if set != nil {
				set(&x)
			}
		case <-ctx.Done():
			return x
		}
	}
	return x
}

// opRow / errRow — SAF: okunan satırlar; veri yoksa satır yok.
func (x mailExtras) opRow() []mailRow {
	if x.TopOp == "" {
		return nil
	}
	segs := []mailSeg{bold(mailClip(x.TopOp, 160))}
	if x.TopOpShare >= 1 {
		num := chstore.TRNum(float64(int(x.TopOpShare + 0.5)))
		segs = append(segs, seg("\nHataların %"+num+chstore.TRPossessive(num)+" burada"))
	}
	return []mailRow{{"En çok nerede", segs}}
}

func (x mailExtras) errRow() []mailRow {
	if x.ErrType == "" {
		return nil
	}
	if m := mailClip(x.ErrMessage, 160); m != "" {
		return []mailRow{{"En sık hata", []mailSeg{seg(m + "\n" + x.ErrType)}}}
	}
	return []mailRow{{"En sık hata", []mailSeg{seg(x.ErrType)}}}
}

// mailMemo — alertView'ın mail kısmı: bir bildirimde bir kez okunur.
type mailMemo struct {
	mailOnce   sync.Once
	mailExtras mailExtras
}
