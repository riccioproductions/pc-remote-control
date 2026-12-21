package sicurezza

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var chiave = []byte(strings.Repeat("k", 32))

func TestFirma(t *testing.T) {
	ora := time.Unix(1_800_000_000, 0)
	v := NuovoVerificatore()
	v.Adesso = func() time.Time { return ora }
	corpo := []byte(`{"a":1}`)
	r := httptest.NewRequest("POST", "/api/x", nil)
	Firma(r, "d1", chiave, corpo, ora)

	if err := v.Verifica(r, "d1", chiave, []byte(`{"a":2}`)); err != ErrFirma {
		t.Fatalf("corpo alterato: %v", err)
	}
	if err := v.Verifica(r, "d1", []byte(strings.Repeat("z", 32)), corpo); err != ErrFirma {
		t.Fatalf("chiave errata: %v", err)
	}
	if err := v.Verifica(r, "d1", chiave, corpo); err != nil {
		t.Fatalf("firma valida rifiutata: %v", err)
	}
	if err := v.Verifica(r, "d1", chiave, corpo); err != ErrReplay {
		t.Fatalf("replay accettato: %v", err)
	}
	altro := httptest.NewRequest("POST", "/api/y", nil)
	altro.Header = r.Header.Clone()
	if err := v.Verifica(altro, "d1", chiave, corpo); err != ErrFirma {
		t.Fatalf("percorso alterato: %v", err)
	}
	if err := v.Verifica(httptest.NewRequest("GET", "/", nil), "d1", chiave, nil); err != ErrFormato {
		t.Fatalf("senza firma: %v", err)
	}
}

func TestOrario(t *testing.T) {
	ora := time.Unix(1_800_000_000, 0)
	v := NuovoVerificatore()
	v.Adesso = func() time.Time { return ora }
	for scarto, atteso := range map[time.Duration]error{
		-31 * time.Second: ErrOrario, 31 * time.Second: ErrOrario, -30 * time.Second: nil, 30 * time.Second: nil,
	} {
		r := httptest.NewRequest("GET", "/api/x", nil)
		Firma(r, "d", chiave, nil, ora.Add(scarto))
		if err := v.Verifica(r, "d", chiave, nil); err != atteso {
			t.Errorf("scarto %v: %v, atteso %v", scarto, err, atteso)
		}
	}
}

// Una richiesta col timestamp nel futuro resta valida 60 s: il nonce va ricordato per tutto il tempo.
func TestReplayFuturo(t *testing.T) {
	ora := time.Unix(1_800_000_000, 0)
	v := NuovoVerificatore()
	v.Adesso = func() time.Time { return ora }
	r := httptest.NewRequest("GET", "/api/x", nil)
	Firma(r, "d", chiave, nil, ora.Add(30*time.Second))
	if err := v.Verifica(r, "d", chiave, nil); err != nil {
		t.Fatal(err)
	}
	ora = ora.Add(60 * time.Second)
	if err := v.Verifica(r, "d", chiave, nil); err != ErrReplay {
		t.Fatalf("atteso replay, ottenuto %v", err)
	}
}

func TestLimitatore(t *testing.T) {
	ora := time.Unix(1_800_000_000, 0)
	l := NuovoLimitatore(3)
	l.Adesso = func() time.Time { return ora }
	for i := range 4 {
		if ok := l.Permesso("a"); ok != (i < 3) {
			t.Fatalf("richiesta %d: %v", i, ok)
		}
	}
	ora = ora.Add(time.Minute)
	if !l.Permesso("a") {
		t.Fatal("la finestra non si riapre")
	}
	for range 5 {
		l.Errore("b")
	}
	if l.Permesso("b") || !l.Permesso("c") {
		t.Fatal("il blocco deve valere solo per chi sbaglia")
	}
	ora = ora.Add(5*time.Minute + time.Second)
	if !l.Permesso("b") {
		t.Fatal("il blocco non scade")
	}
}

func TestCodice(t *testing.T) {
	c := Codice(8)
	if len(c) != 8 || strings.ContainsAny(c, "01OIL") || c == Codice(8) {
		t.Fatalf("codice non valido: %s", c)
	}
}
