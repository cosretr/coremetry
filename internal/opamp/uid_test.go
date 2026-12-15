// OpAMP dilim 1a — instance UID sözleşmesi (docs/agent/opamp-server-design.md
// §S1): 16 bayt, kanonik 36 karakterlik küçük harfli metin, sunucu UID
// üretmez ve değiştirmez. UUIDv7 SHOULD'dur: başka sürüm reddedilmez, V7
// bayrağıyla işaretlenir.
package opamp

import "testing"

func TestParseInstanceUIDBytes(t *testing.T) {
	v7 := []byte{0x01, 0x93, 0x2b, 0x4c, 0x5d, 0x6e, 0x7f, 0x80, 0x91, 0xa2, 0xb3, 0xc4, 0xd5, 0xe6, 0xf7, 0x08}
	v4 := []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x47, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00}
	cases := []struct {
		name    string
		in      []byte
		want    string
		wantV7  bool
		wantErr error
	}{
		{"v7", v7, "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708", true, nil},
		{"v4 kabul, V7 değil", v4, "11223344-5566-4788-99aa-bbccddeeff00", false, nil},
		{"boş", nil, "", false, ErrUIDLength},
		{"15 bayt", v7[:15], "", false, ErrUIDLength},
		{"17 bayt", append(append([]byte{}, v7...), 0x01), "", false, ErrUIDLength},
		{"hepsi sıfır", make([]byte, 16), "", false, ErrUIDZero},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseInstanceUID(c.in)
			if err != c.wantErr {
				t.Fatalf("err = %v, istenen %v", err, c.wantErr)
			}
			if err != nil {
				return
			}
			if got.String() != c.want || got.V7() != c.wantV7 {
				t.Fatalf("= %q v7=%v, istenen %q v7=%v", got.String(), got.V7(), c.want, c.wantV7)
			}
		})
	}
}

func TestParseInstanceUIDText(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"kanonik", "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708", "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708", false},
		{"büyük harf küçültülür", "01932B4C-5D6E-7F80-91A2-B3C4D5E6F708", "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708", false},
		{"boşluk kırpılır", "  01932b4c-5d6e-7f80-91a2-b3c4d5e6f708\n", "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708", false},
		{"tiresiz 32 hex reddedilir", "01932b4c5d6e7f8091a2b3c4d5e6f708", "", true},
		{"tire yeri yanlış", "01932b4c5-d6e-7f80-91a2-b3c4d5e6f708", "", true},
		{"hex dışı", "01932b4c-5d6e-7f80-91a2-b3c4d5e6f7zz", "", true},
		{"kısa", "01932b4c-5d6e-7f80-91a2", "", true},
		{"boş", "", "", true},
		{"sıfır UID", "00000000-0000-0000-0000-000000000000", "", true},
		{"süslü parantezli", "{01932b4c-5d6e-7f80-91a2-b3c4d5e6f708}", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseInstanceUIDText(c.in)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, hata bekleniyor mu: %v", err, c.wantErr)
			}
			if err == nil && got.String() != c.want {
				t.Fatalf("= %q, istenen %q", got.String(), c.want)
			}
		})
	}
}

// Bayt ve metin yolu aynı değeri vermeli (gidiş-dönüş).
func TestInstanceUIDRoundTrip(t *testing.T) {
	b := []byte{0x01, 0x93, 0x2b, 0x4c, 0x5d, 0x6e, 0x7f, 0x80, 0x91, 0xa2, 0xb3, 0xc4, 0xd5, 0xe6, 0xf7, 0x08}
	u, err := ParseInstanceUID(b)
	if err != nil {
		t.Fatal(err)
	}
	u2, err := ParseInstanceUIDText(u.String())
	if err != nil {
		t.Fatal(err)
	}
	if u != u2 {
		t.Fatalf("gidiş-dönüş bozuk: %v != %v", u, u2)
	}
}
