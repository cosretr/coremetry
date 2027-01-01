//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Onay bağlantısı ikinci açılışta da geçerli (posta tarayıcısı ya da sayfa yenilemesi);
// gönderilemeyen posta "gönderildi" damgası almaz.
func TestCHSmokeStatusSubscriberConfirm(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	email := fmt.Sprintf("smoke-%d@example.test", time.Now().UnixNano())
	token, err := st.AddStatusSubscriber(ctx, email, false)
	if err != nil || token == "" {
		t.Fatalf("kayıt: token=%q err=%v", token, err)
	}
	subs, err := st.ListStatusSubscribers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range subs {
		if s.Email == email && s.ConfirmSentAt != 0 {
			t.Errorf("gönderilmeyen posta damgalandı: %d", s.ConfirmSentAt)
		}
	}
	for i := range 2 {
		if got, err := st.ConfirmStatusSubscriber(ctx, token); err != nil || got != email {
			t.Errorf("%d. açılış: %q, %v", i+1, got, err)
		}
	}
}
