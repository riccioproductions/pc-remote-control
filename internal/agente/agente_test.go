package agente

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Su un PC reale deve trovare almeno una scheda con MAC e IP di casa, e nessuna scheda virtuale.
func TestSchede(t *testing.T) {
	s := Schede()
	for _, ip := range s.IP {
		if a, err := netip.ParseAddr(ip); err != nil || !a.IsPrivate() {
			t.Errorf("IP inatteso: %s", ip)
		}
	}
	if runtime.GOOS == "windows" {
		t.Logf("schede: %d, tailscale rilevato: %v", len(s.MAC), s.IPTailscale != "")
		if len(s.MAC) == 0 || len(s.IP) == 0 {
			t.Error("nessuna scheda di rete rilevata")
		}
	}
	for _, n := range []string{"vEthernet (WSL)", "Tailscale", "Loopback Pseudo-Interface 1"} {
		if !virtuale(n) {
			t.Error("dovrebbe essere virtuale:", n)
		}
	}
	if virtuale("Ethernet") || virtuale("Ethernet 2") {
		t.Error("Ethernet scambiata per virtuale")
	}
}

func TestPannelloProtetto(t *testing.T) {
	a, err := Nuovo(filepath.Join(t.TempDir(), "pc.json"), Sistema{Nome: "X"})
	if err != nil {
		t.Fatal(err)
	}
	h := a.Pannello("gettone")
	prova := func(host, percorso, origine, biscottoV string) int {
		r := httptest.NewRequest("GET", percorso, nil)
		r.Host = host
		if origine != "" {
			r.Header.Set("Origin", origine)
		}
		if biscottoV != "" {
			r.AddCookie(&http.Cookie{Name: biscotto, Value: biscottoV})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range []struct {
		host, percorso, origine, biscotto string
		atteso                            int
	}{
		{IndirizzoPannello, "/stato", "", "", 403},
		{IndirizzoPannello, "/stato", "", "sbagliato", 403},
		{IndirizzoPannello, "/?t=sbagliato", "", "", 403},
		{IndirizzoPannello, "/?t=gettone", "", "", 303},
		{IndirizzoPannello, "/stato", "", "gettone", 200},
		{IndirizzoPannello, "/", "", "gettone", 200},
		{IndirizzoPannello, "/stato", "https://altro.example", "gettone", 403},
		{"cattivo.example:47800", "/stato", "", "gettone", 403},
	} {
		if n := prova(c.host, c.percorso, c.origine, c.biscotto); n != c.atteso {
			t.Errorf("%+v: ottenuto %d", c, n)
		}
	}
	if strings.Contains(IndirizzoPannello, "0.0.0.0") {
		t.Error("il pannello non deve essere raggiungibile dalla rete")
	}
}
