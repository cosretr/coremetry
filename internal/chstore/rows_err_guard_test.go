package chstore

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/config"
)

// v1.0.3 — yarıda kesilen sorgu (zaman aşımı, kopan bağlantı) hatayı Next()'te
// değil Err()'de verir. 731 döngünün 84'ü Err()'e bakmıyordu: eksik liste tam
// gibi dönüyor, bazıları önbelleğe giriyordu. Yeni döngü de bakmak zorunda.
func TestEveryRowsLoopChecksErr(t *testing.T) {
	// Veritabanı satırı olmayan iki yineleyici.
	exempt := map[string]bool{"api/jsonsafe.go scrub": true, "selfobs/otlpenc/encode.go pointAttrs": true}
	fset, loops := token.NewFileSet(), 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		for _, dd := range f.Decls {
			fn, ok := dd.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			missing, n := rowsLoopsWithoutErr(fn.Body)
			loops += n
			rel := filepath.ToSlash(strings.TrimPrefix(p, ".."+string(filepath.Separator)))
			for _, pos := range missing {
				if !exempt[rel+" "+fn.Name.Name] {
					t.Errorf("%s:%d %s: döngüden sonra Err() yok — asıl veri ise hatayı döndür, ek bilgi ise LogCutRows",
						rel, fset.Position(pos).Line, fn.Name.Name)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if loops < 500 {
		t.Fatalf("yalnız %d döngü tarandı — tarama bozulmuş", loops)
	}
}

// rowsLoopsWithoutErr — `for x.Next()` döngüleri; x'e yeni değer atanmadan önce
// x.Err() çağrılmayanlar.
func rowsLoopsWithoutErr(body *ast.BlockStmt) (missing []token.Pos, loops int) {
	type ev struct {
		pos        token.Pos
		name, kind string
	}
	var evs []ev
	method := func(e ast.Expr, name string) (string, bool) {
		c, ok := e.(*ast.CallExpr)
		if !ok || len(c.Args) != 0 {
			return "", false
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || s.Sel.Name != name {
			return "", false
		}
		id, ok := s.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		return id.Name, true
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.ForStmt:
			if x, ok := method(v.Cond, "Next"); ok {
				evs = append(evs, ev{v.Pos(), x, "loop"})
			}
		case *ast.AssignStmt:
			for _, l := range v.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					evs = append(evs, ev{v.Pos(), id.Name, "set"})
				}
			}
		case *ast.CallExpr:
			if x, ok := method(v, "Err"); ok {
				evs = append(evs, ev{v.Pos(), x, "err"})
			}
		}
		return true
	})
	for i, e := range evs {
		if e.kind != "loop" {
			continue
		}
		loops++
		checked := false
		for _, g := range evs[i+1:] {
			if g.name == e.name {
				checked = g.kind == "err"
				break
			}
		}
		if !checked {
			missing = append(missing, e.pos)
		}
	}
	return missing, loops
}

// Sayfanın asıl verisi: kesilen sorgu boş liste değil hata döner.
func TestCutQueryReturnsError(t *testing.T) {
	ctx, cut, to := context.Background(), errors.New("timeout exceeded"), time.Now()
	from := to.Add(-time.Hour)
	for name, run := range map[string]func(*Store) error{
		"üst SQL":            func(s *Store) error { _, err := scanTopSQL(ctx, s, "", nil); return err },
		"postgres ölçümleri": func(s *Store) error { _, err := scanMetricMap(ctx, s, "", nil); return err },
		"postgres kilitleri": func(s *Store) error { _, err := s.queryPgLocks(ctx, from, to, "", false); return err },
		"durum sayfası":      func(s *Store) error { _, err := s.ComponentUptime(ctx, "m1", 7); return err },
		"MV şekil denetimi":  func(s *Store) error { return s.weightedQueryMatchesInner(ctx, "SELECT 1", "t") },
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(&Store{conn: svcMapCutConn{err: cut}}); !errors.Is(err, cut) {
				t.Fatalf("err = %v, beklenen %v", err, cut)
			}
			if err := run(&Store{conn: svcMapCutConn{}}); err != nil {
				t.Fatalf("gerçekten boş sonuç hata sayıldı: %v", err)
			}
		})
	}
	if _, ok := (&Store{conn: svcMapCutConn{err: cut}, cfg: config.CHConfig{ClusterName: "c"}}).columnTypeCluster(ctx, "t", []string{"c"}); ok {
		t.Fatal("kesilen sütun tipi okuması başarılı sayıldı")
	}
}
