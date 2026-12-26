package topology

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// Bir geçiş düşünce ötekiler yine yazılır; süre dolunca kalanlar başlamaz.
func TestRunPasses(t *testing.T) {
	run := func(budget time.Duration) (ran []string) {
		mk := func(n string, err error) pass {
			return pass{n, func(context.Context, time.Time) error {
				ran = append(ran, n)
				time.Sleep(2 * time.Millisecond)
				return err
			}}
		}
		runPasses(context.Background(), time.Now(), budget, []pass{mk("a", errors.New("i/o timeout")), mk("b", nil), mk("c", nil)})
		return ran
	}
	if got := run(time.Minute); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("koşan %v", got)
	}
	if got := run(time.Millisecond); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("süre dolunca koşan %v", got)
	}
}
