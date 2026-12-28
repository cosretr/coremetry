package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// The questions about IIS application pools (docs/agent/iis-tracing-plan.md,
// "Ekran"). Pure: a report and what the operator types go in, a choice comes
// out. Nothing is changed before every question is answered.

// poolPick is the operator's choice.
type poolPick struct {
	all   bool              // also the pools created later
	pools []string          // as the server spells them; with all: the ones there now
	names map[string]string // service names that were changed
	// restart — pools the operator wants restarted now. Nothing outside this
	// list is ever restarted.
	restart []string
}

// tracing is the block for agent.yaml; old is the one there now. Names given
// to pools that are not chosen stay: they do no harm and somebody chose them.
func (p poolPick) tracing(old *config.Tracing) config.Tracing {
	t := config.Tracing{Pools: config.PoolChoice{All: p.all}}
	if !p.all {
		t.Pools.Names = p.pools
	}
	if old != nil {
		t.ServiceNames = maps.Clone(old.ServiceNames)
	}
	for pool, name := range p.names {
		maps.DeleteFunc(t.ServiceNames, func(k, _ string) bool { return iispool.Key(k) == iispool.Key(pool) })
		if t.ServiceNames == nil {
			t.ServiceNames = map[string]string{}
		}
		t.ServiceNames[pool] = name
	}
	return t
}

func has(names []string, pool string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return iispool.Key(n) == iispool.Key(pool) })
}

// numbered — the pools that can be chosen, in the order of the screen, and
// the others. One that is chosen already but cannot be traced now keeps its
// number: it may stay chosen.
func numbered(rep tracing.Report) (list, rest []tracing.PoolStatus) {
	var stuck []tracing.PoolStatus
	for _, p := range rep.Pools {
		switch {
		case p.Selectable():
			list = append(list, p)
		case p.Selected:
			stuck = append(stuck, p)
		default:
			rest = append(rest, p)
		}
	}
	return append(list, stuck...), rest
}

// pickFlag reads -iis-pools: all, none, or names separated by commas.
func pickFlag(spec string, rep tracing.Report) (poolPick, error) {
	var p poolPick
	names, all, err := splitPools(spec)
	if err != nil {
		return p, err
	}
	if all {
		p.all = true
		for _, x := range rep.Pools {
			p.pools = append(p.pools, x.Name)
		}
		return p, nil
	}
	var unknown []string
	for _, n := range names {
		x, ok := rep.Pool(n)
		if !ok {
			unknown = append(unknown, strconv.Quote(n))
		} else if !has(p.pools, x.Name) {
			p.pools = append(p.pools, x.Name)
		}
	}
	if len(unknown) > 0 {
		var there []string
		for _, x := range rep.Pools {
			there = append(there, x.Name)
		}
		why := "sunucudaki havuzlar: " + strings.Join(there, ", ")
		if len(there) == 0 && rep.Server.Text != "" {
			why = rep.Server.Text
		}
		return poolPick{}, fmt.Errorf("-iis-pools: bu sunucuda olmayan havuz: %s (%s)", strings.Join(unknown, ", "), why)
	}
	return p, nil
}

func splitPools(spec string) (names []string, all bool, err error) {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "":
		return nil, false, errors.New(`-iis-pools: all, none ya da virgülle ayrılmış havuz adları bekleniyor`)
	case "all":
		return nil, true, nil
	case "none":
		return nil, false, nil
	}
	for _, n := range strings.Split(spec, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	if names == nil {
		return splitPools("")
	}
	return names, false, nil
}

var (
	dashRE  = regexp.MustCompile(`\s*[-–]\s*`)
	rangeRE = regexp.MustCompile(`^([0-9]{1,6})(?:-([0-9]{1,6}))?$`)
)

// lower also for İ and I, which are both i here.
func lower(s string) string {
	return strings.ToLower(strings.NewReplacer("İ", "i", "I", "i").Replace(strings.TrimSpace(s)))
}

// parseNumbers reads "1,3", "1-3", "hepsi" or "hiçbiri"; n is the last number
// of the list. The numbers come back in order, each once.
func parseNumbers(s string, n int) (nums []int, all bool, err error) {
	s = lower(s)
	switch s {
	case "hepsi":
		return nil, true, nil
	case "hiçbiri", "hicbiri":
		return nil, false, nil
	}
	seen := map[int]bool{}
	for _, f := range strings.FieldsFunc(dashRE.ReplaceAllString(s, "-"), func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' }) {
		m := rangeRE.FindStringSubmatch(f)
		if m == nil {
			return nil, false, fmt.Errorf("%q anlaşılmadı: numara, aralık, hepsi ya da hiçbiri yazın", f)
		}
		from, _ := strconv.Atoi(m[1])
		to := from
		if m[2] != "" {
			to, _ = strconv.Atoi(m[2])
		}
		if from > to {
			return nil, false, fmt.Errorf("%q: aralık küçük numaradan başlamalı", f)
		}
		for _, x := range []int{from, to} {
			if x < 1 || x > n {
				return nil, false, fmt.Errorf("%d listede yok", x)
			}
		}
		for i := from; i <= to; i++ {
			seen[i] = true
		}
	}
	if len(seen) == 0 {
		return nil, false, fmt.Errorf("%q anlaşılmadı: numara, aralık, hepsi ya da hiçbiri yazın", s)
	}
	return slices.Sorted(maps.Keys(seen)), false, nil
}

// errNoAnswer — the input ended in the middle of the questions.
var errNoAnswer = errors.New("soruya cevap gelmedi; hiçbir havuz değiştirilmedi")

type prompt struct {
	in    *bufio.Reader
	out   io.Writer
	intro string // said before the first question
	later string // the command that asks again; "" = the general one
}

func (c *prompt) say(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

func (c *prompt) ask(question string) (string, error) {
	c.say("%s", question)
	s, err := c.in.ReadString('\n')
	if err != nil && (s == "" || !errors.Is(err, io.EOF)) {
		c.say("\n")
		return "", errNoAnswer
	}
	return strings.TrimSpace(s), nil
}

// choose asks everything. restartNow: -recycle-pools was given, so the last
// question is answered already.
func (c *prompt) choose(rep tracing.Report, restartNow bool) (poolPick, error) {
	list, rest := numbered(rep)
	c.say("Bu sunucudaki IIS havuzları:\n\n")
	poolTable(c.out, list, rest)
	poolNotes(c.out, list)
	for _, p := range list {
		if p.State == tracing.TakenBack {
			c.say("  %s: %s. Seçerseniz izleme yeniden denenir.\n", p.Name, p.Reason.Text)
		} else if p.Reason.Code == tracing.CodeRemoteOff {
			c.say("  %s: %s. Seçseniz de oradan açılana kadar izlenmez.\n", p.Name, p.Reason.Text)
		}
	}
	var before []string
	for i, p := range list {
		if p.Selected {
			before = append(before, strconv.Itoa(i+1))
		}
	}
	// Enter: every pool (operator 2026-12-25, as OneAgent does), or what is
	// chosen already. Restarting stays a question of its own.
	enter, words := "hepsi", "hiçbiri"
	if before != nil {
		c.say("  Şu an seçili: %s. Yeni cevap bu seçimin yerine geçer.\n", strings.Join(before, ","))
		if len(before) < len(list) {
			enter, words = strings.Join(before, ","), "hepsi; hiçbiri"
		}
	}
	c.say("\n")
	question := fmt.Sprintf("Hangileri izlensin? (Enter = %s; seçmek için: 1,3 ya da 1-3; %s): ", enter, words)

	var pick poolPick
	var chosen []tracing.PoolStatus
	for {
		s, err := c.ask(question)
		if err != nil {
			return poolPick{}, err
		}
		nums, all, err := parseNumbers(cmp.Or(s, enter), len(list))
		if err != nil {
			c.say("  %v\n", err)
			continue
		}
		pick, chosen = poolPick{all: all}, nil
		if all {
			chosen = slices.Clone(list)
			c.say("  Bundan sonra açılan havuzlar da izlenir.\n")
		}
		for _, n := range nums {
			chosen = append(chosen, list[n-1])
		}
		for _, p := range chosen {
			pick.pools = append(pick.pools, p.Name)
		}
		var out []string
		for _, p := range list {
			if p.Selected && !has(pick.pools, p.Name) {
				out = append(out, p.Name)
			}
		}
		if out == nil {
			break
		}
		if yes, err := c.yes("İzlemeden çıkacak: "+strings.Join(out, ", ")+". Devam edilsin mi? (e = evet, Enter = hayır): ", false); err != nil {
			return poolPick{}, err
		} else if yes {
			break
		}
	}
	if len(chosen) == 0 {
		return pick, nil
	}
	was := map[string]string{}
	for _, p := range chosen {
		was[p.Name] = p.Service
	}
	if err := c.serviceNames(&pick, chosen); err != nil {
		return poolPick{}, err
	}

	for _, p := range chosen {
		if needsRestart(p, was[p.Name]) {
			pick.restart = append(pick.restart, p.Name)
		}
	}
	if restartNow || pick.restart == nil {
		return pick, nil
	}
	c.say(`
İzleme, havuz yeniden başlayınca devreye girer.
  1) Bekle: havuzun kendi yeniden başlamasında devreye girsin
  2) Şimdi yeniden başlat: %s
     (ilk istekler yavaşlar, bellekte tutulan oturumlar düşer)
`, strings.Join(pick.restart, ", "))
	for {
		s, err := c.ask("Seçiminiz [1]: ")
		if err != nil {
			return poolPick{}, err
		}
		switch s {
		case "", "1":
			pick.restart = nil
			return pick, nil
		case "2":
			return pick, nil
		}
		c.say("  1 ya da 2 yazın.\n")
	}
}

// serviceNames shows the names and lets the operator change them.
func (c *prompt) serviceNames(pick *poolPick, chosen []tracing.PoolStatus) error {
	for {
		c.say("\n")
		w := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
		by := map[string][]string{}
		for _, p := range chosen {
			if p.Selectable() {
				fmt.Fprintf(w, "  %s\t-> %s\n", p.Name, p.Service)
			} else {
				fmt.Fprintf(w, "  %s\t-> %s (şu an izlenemez)\n", p.Name, p.Service)
			}
			by[p.Service] = append(by[p.Service], p.Name)
		}
		_ = w.Flush()
		for _, n := range slices.Sorted(maps.Keys(by)) {
			if len(by[n]) > 1 {
				c.say("  Uyarı: %s Coremetry'de tek servis görünür (%s).\n", strings.Join(by[n], " ve "), n)
			}
		}
		yes, err := c.yes("Adlar doğru mu? (Enter = evet, h = değiştir): ", true)
		if err != nil || yes {
			return err
		}
		for i := range chosen {
			p := &chosen[i]
			for {
				s, err := c.ask(fmt.Sprintf("  %s için ad [%s]: ", p.Name, p.Service))
				if err != nil {
					return err
				}
				if s == "" || s == p.Service {
					break
				}
				if !config.ValidServiceName(s) {
					c.say("  Ad harf ya da rakamla başlar; harf (Türkçe harfsiz), rakam, nokta, alt çizgi ve tire olur; en çok 128.\n")
					continue
				}
				if pick.names == nil {
					pick.names = map[string]string{}
				}
				pick.names[p.Name], p.Service = s, s
				break
			}
		}
	}
}

// yes asks until the answer is one; Enter means def.
func (c *prompt) yes(question string, def bool) (bool, error) {
	for {
		s, err := c.ask(question)
		if err != nil {
			return false, err
		}
		switch lower(s) {
		case "":
			return def, nil
		case "e", "evet":
			return true, nil
		case "h", "hayır", "hayir":
			return false, nil
		}
		c.say("  e ya da h yazın.\n")
	}
}

// needsRestart — would tracing under this name start only with a restart of
// the pool, and is there a process to restart?
func needsRestart(p tracing.PoolStatus, was string) bool {
	if p.Workers == 0 || p.Run == tracing.Stopped || !p.Selectable() || p.Reason.Code == tracing.CodeRemoteOff {
		return false
	}
	return !p.Written || p.Restart || p.Service != was
}

func runText(p tracing.PoolStatus) string {
	switch p.Run {
	case tracing.Started:
		return "çalışıyor"
	case tracing.Stopped:
		return "durmuş"
	}
	return "bilinmiyor"
}

func sitesText(p tracing.PoolStatus) string {
	s := []rune(strings.Join(p.Sites, ", "))
	if len(s) == 0 {
		return "-"
	}
	if len(s) > 40 {
		return string(s[:39]) + "…"
	}
	return string(s)
}

// poolTable is the list with numbers; rest are pools that cannot be chosen.
func poolTable(out io.Writer, list, rest []tracing.PoolStatus) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	wide := max(2, len(strconv.Itoa(len(list))))
	fmt.Fprintf(w, "  %*s\tHavuz\tDurum\tSite\tCoremetry'deki adı\n", wide, "No")
	for i, p := range list {
		if !p.Selectable() {
			fmt.Fprintf(w, "  %*d\t%s\tizlenemez: %s\n", wide, i+1, p.Name, p.Reason.Text)
			continue
		}
		fmt.Fprintf(w, "  %*d\t%s\t%s\t%s\t%s\n", wide, i+1, p.Name, runText(p), sitesText(p), p.Service)
	}
	for _, p := range rest {
		fmt.Fprintf(w, "  %*s\t%s\tizlenemez: %s\n", wide, "-", p.Name, p.Reason.Text)
	}
	_ = w.Flush()
}
