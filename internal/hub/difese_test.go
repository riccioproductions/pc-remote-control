package hub_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	p "pcremote/internal"
)

func diretta(h http.Handler, metodo, da, percorso string, in, out any) int {
	b, _ := json.Marshal(in)
	r := httptest.NewRequest(metodo, percorso, bytes.NewReader(b))
	r.RemoteAddr, r.Host = da, "192.168.1.20:8787"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	json.Unmarshal(w.Body.Bytes(), out)
	return w.Code
}

// Chi si mette in mezzo non può ripetere l'abbinamento fino a trovare un codice di 6 cifre uguale.
func TestTentativiDiAbbinamentoLimitati(t *testing.T) {
	b, riusciti := nuovo(t), 0
	for i := range 300 {
		da, ini := fmt.Sprintf("192.168.1.%d:1", i%250+1), p.Iniziato{}
		if diretta(b.h.PerPC(), "POST", da, "/pc/inizio", p.Inizio{Nome: "x", Impegno: p.Impegno("n")}, &ini) == 200 {
			riusciti++
		}
		diretta(b.h.PerPC(), "POST", da, "/pc/rivela", p.Rivela{ID: ini.ID, Nonce: "sbagliato"}, &struct{}{})
		if n := diretta(b.h.PerPC(), "POST", da, "/pc/rivela", p.Rivela{ID: ini.ID, Nonce: "n"}, &struct{}{}); n == 200 {
			t.Fatal("un tentativo bruciato è tornato valido")
		}
	}
	if riusciti != 20 {
		t.Fatalf("tentativi possibili: %d", riusciti)
	}
}

func TestSoloReteDiCasa(t *testing.T) {
	b := nuovo(t)
	for da, atteso := range map[string]int{"192.168.1.5:1": 200, "10.0.0.2:1": 200, "100.100.1.2:1": 200, "[fd00::1]:1": 200,
		"[fe80::1%eth0]:1": 200, "[::ffff:192.168.1.6]:1": 200, "8.8.8.8:1": 403, "[2001:db8::1]:1": 403, "[::ffff:8.8.8.8]:1": 403} {
		if n := diretta(b.h.Pagina(), "GET", da, "/", nil, &struct{}{}); n != atteso {
			t.Errorf("pagina da %s: %d", da, n)
		}
		if n := diretta(b.h.PerPC(), "POST", da, "/pc/esito", p.Rivela{}, &struct{}{}); n != atteso {
			t.Errorf("PC da %s: %d", da, n)
		}
	}
}

// Dopo aver ricollegato un telefono la pagina si richiude da sola, anche se l'opzione resta su "si".
func TestRiaperturaSiRichiude(t *testing.T) {
	b := nuovo(t)
	b.h.Riapri = true
	pagina := b.browser()
	_, d := pagina("POST", "/setup/invito")
	b.abbinaTelefono(d["codice"].(string))
	if n, _ := pagina("GET", "/setup/stato"); n != 410 {
		t.Fatalf("pagina ancora aperta: %d", n)
	}
}
