package hub_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	p "pcremote/internal"
	"pcremote/internal/agente"
	"pcremote/internal/hub"
	"pcremote/internal/sicurezza"
)

type rete struct{}

func (rete) Stato() hub.StatoRete {
	return hub.StatoRete{Fase: "pronta", URL: "https://telecomando.prova.ts.net"}
}
func (rete) Chi(context.Context, string) string { return "iphone-prova" }

type banco struct {
	t           *testing.T
	h           *hub.Hub
	file        string
	tel, pc, pg *httptest.Server
	mu          sync.Mutex
	sveglie     [][]string
	eseguiti    chan string
	fallisci    bool
}

func nuovo(t *testing.T) *banco {
	b := &banco{t: t, file: filepath.Join(t.TempDir(), "c.json"), eseguiti: make(chan string, 5)}
	h, err := hub.Nuovo(b.file, rete{})
	if err != nil {
		t.Fatal(err)
	}
	h.Sveglia = func(mac, _ []string) error {
		b.mu.Lock()
		b.sveglie = append(b.sveglie, mac)
		b.mu.Unlock()
		return nil
	}
	h.Sonda = func(string, []string) bool { return false }
	b.h = h
	b.tel, b.pg = httptest.NewServer(h.PerTelefoni()), httptest.NewServer(h.Pagina())
	b.pc = httptest.NewUnstartedServer(h.PerPC())
	b.pc.TLS = h.TLS()
	b.pc.StartTLS()
	t.Cleanup(func() {
		b.pc.CloseClientConnections()
		b.tel.Close()
		b.pg.Close()
		b.pc.Close()
	})
	return b
}

type telefono struct {
	b          *banco
	id, chiave string
}

func (c telefono) chiama(metodo, percorso string, in any) (int, map[string]any) {
	c.b.t.Helper()
	var corpo []byte
	if in != nil {
		corpo, _ = json.Marshal(in)
	}
	r, _ := http.NewRequest(metodo, c.b.tel.URL+percorso, bytes.NewReader(corpo))
	if c.id != "" {
		k, _ := hex.DecodeString(c.chiave)
		sicurezza.Firma(r, c.id, k, corpo, time.Now())
	}
	return manda(c.b.t, http.DefaultClient, r)
}

func manda(t *testing.T, c *http.Client, r *http.Request) (int, map[string]any) {
	t.Helper()
	ris, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer ris.Body.Close()
	out := map[string]any{}
	json.NewDecoder(ris.Body).Decode(&out)
	return ris.StatusCode, out
}

func (b *banco) browser() func(metodo, percorso string) (int, map[string]any) {
	j, _ := cookiejar.New(nil)
	c := &http.Client{Jar: j}
	return func(metodo, percorso string) (int, map[string]any) {
		r, _ := http.NewRequest(metodo, b.pg.URL+percorso, nil)
		return manda(b.t, c, r)
	}
}

func (b *banco) abbinaTelefono(codice string) telefono {
	b.t.Helper()
	n, d := telefono{b: b}.chiama("POST", "/api/abbina", map[string]string{"codice": codice})
	if n != 200 {
		b.t.Fatalf("abbinamento: %d %v", n, d)
	}
	return telefono{b, d["id"].(string), d["chiave"].(string)}
}

func (b *banco) avviaPC(ctx context.Context, file string) *agente.Agente {
	a, err := agente.Nuovo(file, agente.Sistema{Nome: "SALOTTO",
		Presenza: func() p.Presenza {
			return p.Presenza{MAC: []string{"aa:bb:cc:dd:ee:ff"}, IP: []string{"192.168.1.10"}, IPTailscale: "100.100.1.2", Avvio: 1000}
		},
		Esegui: func(az string) error {
			b.eseguiti <- az
			if b.fallisci {
				return errors.New("rifiutato")
			}
			return nil
		}})
	if err != nil {
		b.t.Fatal(err)
	}
	a.Trova = func(context.Context) []string { return []string{b.pc.Listener.Addr().String()} }
	go a.Avvia(ctx)
	return a
}

func aspetta(t *testing.T, cosa string, fn func() bool) {
	t.Helper()
	for fine := time.Now().Add(15 * time.Second); time.Now().Before(fine); time.Sleep(300 * time.Millisecond) {
		if fn() {
			return
		}
	}
	t.Fatalf("tempo scaduto: %s", cosa)
}

func primo(d map[string]any, chiave string) map[string]any {
	l, _ := d[chiave].([]any)
	if len(l) == 0 {
		return nil
	}
	return l[0].(map[string]any)
}

// Percorso completo con il vero programma del PC: pagina -> PC -> telefono -> comandi -> revoca.
func TestPercorsoCompleto(t *testing.T) {
	t.Parallel()
	b := nuovo(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	pagina := b.browser()
	b.avviaPC(ctx, filepath.Join(t.TempDir(), "pc.json"))

	var att map[string]any
	aspetta(t, "richiesta del PC", func() bool { _, d := pagina("GET", "/setup/stato"); att = primo(d, "attese"); return att != nil })
	if att["nome"] != "SALOTTO" || len(att["codice"].(string)) != 7 {
		t.Fatalf("richiesta: %v", att)
	}
	if n, _ := pagina("POST", "/setup/attese/"+att["id"].(string)+"/approva"); n != 200 {
		t.Fatal("approvazione", n)
	}
	_, inv := pagina("POST", "/setup/invito")
	codice := inv["codice"].(string)
	tel := b.abbinaTelefono(codice)

	if n, _ := (telefono{b: b}).chiama("POST", "/api/abbina", map[string]string{"codice": codice}); n != 403 {
		t.Fatal("codice riutilizzabile", n)
	}
	if n, _ := pagina("GET", "/setup/stato"); n != 410 {
		t.Fatal("la pagina deve chiudersi dopo il primo telefono", n)
	}

	var pc map[string]any
	aspetta(t, "PC acceso", func() bool {
		_, d := tel.chiama("GET", "/api/stato", nil)
		pc = primo(d, "pc")
		return pc != nil && pc["stato"] == "acceso"
	})
	if pc["rustdesk_auto"] != "100.100.1.2" || pc["accendibile"] != true {
		t.Fatalf("dati rilevati: %v", pc)
	}
	u := "/api/pc/" + pc["id"].(string) + "/"

	if n, _ := tel.chiama("POST", u+"spegni", nil); n != 400 {
		t.Fatal("spegni senza conferma", n)
	}
	for _, az := range []string{"spegni", "riavvia", "sospendi"} {
		if n, d := tel.chiama("POST", u+az, map[string]bool{"conferma": true}); n != 202 {
			t.Fatal(az, n, d)
		}
		select {
		case x := <-b.eseguiti:
			if x != az {
				t.Fatalf("eseguito %s invece di %s", x, az)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("non eseguito:", az)
		}
	}
	if n, _ := tel.chiama("POST", u+"accendi", nil); n != 202 || len(b.sveglie) != 1 || b.sveglie[0][0] != "aa:bb:cc:dd:ee:ff" {
		t.Fatal("accendi", n, b.sveglie)
	}
	if n, _ := tel.chiama("POST", u+"formatta", nil); n != 404 {
		t.Fatal("azione sconosciuta", n)
	}
	if n, _ := tel.chiama("POST", u+"modifica", map[string]string{"nome": "Studio", "rustdesk": "javascript:alert(1)"}); n != 400 {
		t.Fatal("RustDesk non valido accettato", n)
	}
	tel.chiama("POST", u+"modifica", map[string]string{"nome": "Studio", "rustdesk": "123456789"})
	if _, d := tel.chiama("GET", "/api/stato", nil); primo(d, "pc")["nome"] != "Studio" || primo(d, "pc")["rustdesk"] != "123456789" {
		t.Fatal(d)
	}

	// Secondo telefono: aggiunto dal primo, poi revocato senza toccare l'altro.
	_, inv = tel.chiama("POST", "/api/invito", nil)
	tel2 := b.abbinaTelefono(inv["codice"].(string))
	if n, _ := tel.chiama("POST", "/api/telefoni/"+tel2.id+"/revoca", nil); n != 200 {
		t.Fatal("revoca", n)
	}
	if n, d := tel2.chiama("GET", "/api/stato", nil); n != 401 || d["errore"] != "dispositivo_sconosciuto" {
		t.Fatal("telefono revocato ancora attivo", n, d)
	}
	if n, _ := tel.chiama("GET", "/api/stato", nil); n != 200 {
		t.Fatal("il primo telefono deve restare attivo", n)
	}

	// PC spento: prima "verifica", mai "spento" senza un controllo.
	stop()
	aspetta(t, "PC scollegato", func() bool {
		_, d := tel.chiama("GET", "/api/stato", nil)
		s := primo(d, "pc")["stato"]
		if s == "spento" {
			t.Fatal("dichiarato spento senza controllo")
		}
		return s == "verifica"
	})
	if n, d := tel.chiama("POST", u+"sospendi", nil); n != 409 || d["errore"] != "pc_non_collegato" {
		t.Fatal(n, d)
	}
	sorv, basta := context.WithCancel(context.Background())
	defer basta()
	go b.h.Sorveglia(sorv)
	aspetta(t, "PC spento", func() bool {
		_, d := tel.chiama("GET", "/api/stato", nil)
		return primo(d, "pc")["stato"] == "spento"
	})

	// I dati sopravvivono al riavvio della centralina.
	h2, err := hub.Nuovo(b.file, rete{})
	if err != nil {
		t.Fatal(err)
	}
	b2 := &banco{t: t, tel: httptest.NewServer(h2.PerTelefoni())}
	defer b2.tel.Close()
	if n, d := (telefono{b2, tel.id, tel.chiave}).chiama("GET", "/api/stato", nil); n != 200 || primo(d, "pc")["nome"] != "Studio" {
		t.Fatal("dopo il riavvio", n, d)
	}
}

func TestErroreDelPCArrivaAlTelefono(t *testing.T) {
	t.Parallel()
	b := nuovo(t)
	b.fallisci = true
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	pagina := b.browser()
	b.avviaPC(ctx, filepath.Join(t.TempDir(), "pc.json"))
	aspetta(t, "richiesta", func() bool {
		_, d := pagina("GET", "/setup/stato")
		a := primo(d, "attese")
		if a == nil {
			return false
		}
		pagina("POST", "/setup/attese/"+a["id"].(string)+"/approva")
		return true
	})
	_, inv := pagina("POST", "/setup/invito")
	tel := b.abbinaTelefono(inv["codice"].(string))
	id := ""
	aspetta(t, "acceso", func() bool {
		_, d := tel.chiama("GET", "/api/stato", nil)
		id, _ = primo(d, "pc")["id"].(string)
		return primo(d, "pc")["stato"] == "acceso"
	})
	tel.chiama("POST", "/api/pc/"+id+"/sospendi", nil)
	aspetta(t, "errore visibile", func() bool {
		_, d := tel.chiama("GET", "/api/stato", nil)
		e, _ := primo(d, "pc")["errore"].(string)
		return strings.Contains(e, "rifiutato")
	})
}

func TestPaginaProtetta(t *testing.T) {
	t.Parallel()
	b := nuovo(t)
	uno, due := b.browser(), b.browser()
	if n, _ := uno("GET", "/setup/stato"); n != 200 {
		t.Fatal(n)
	}
	if n, _ := due("GET", "/setup/stato"); n != 423 {
		t.Fatal("secondo browser ammesso", n)
	}
	r, _ := http.NewRequest("GET", b.pg.URL+"/", nil)
	r.Host = "cattivo.example.com"
	if n, _ := manda(t, http.DefaultClient, r); n != 403 {
		t.Fatal("DNS rebinding possibile", n)
	}
	r, _ = http.NewRequest("POST", b.pg.URL+"/setup/invito", nil)
	r.Header.Set("Origin", "https://altro.example")
	if n, _ := manda(t, http.DefaultClient, r); n != 403 {
		t.Fatal("origine esterna ammessa", n)
	}
}

func TestSenzaFirmaEBlocco(t *testing.T) {
	t.Parallel()
	b := nuovo(t)
	x := telefono{b, "inesistente", strings.Repeat("00", 32)}
	for range 5 {
		if n, _ := x.chiama("GET", "/api/stato", nil); n != 401 {
			t.Fatal(n)
		}
	}
	if n, _ := x.chiama("GET", "/api/stato", nil); n != 429 {
		t.Fatal("nessun blocco dopo 5 errori", n)
	}
}

func TestAppStatica(t *testing.T) {
	t.Parallel()
	b := nuovo(t)
	leggi := func(u string) string {
		r, err := http.Get(b.tel.URL + u)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var s bytes.Buffer
		s.ReadFrom(r.Body)
		if !strings.Contains(r.Header.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Error("CSP mancante su", u)
		}
		return s.String()
	}
	if !strings.Contains(leggi("/?p=ABCD2345"), `href="manifest.json?p=ABCD2345"`) ||
		!strings.Contains(leggi("/manifest.json?p=ABCD2345"), `"start_url": "./?p=ABCD2345"`) {
		t.Fatal("il codice del QR non arriva all'icona della Home")
	}
	if strings.Contains(leggi(`/?p="><script>`), "<script>\"") || strings.Contains(leggi("/?p=abc"), "?p=") {
		t.Fatal("codice non valido riportato nella pagina")
	}
	if !strings.Contains(leggi("/../centralina.json"), "non_trovato") {
		t.Fatal("percorso esterno servito")
	}
}

// Chi si mette in mezzo presenta un altro certificato: i codici mostrati sono diversi.
func TestCodiceConferma(t *testing.T) {
	if p.CodiceConferma("a", "n", "m") == p.CodiceConferma("b", "n", "m") {
		t.Fatal("il codice non dipende dal certificato")
	}
}
